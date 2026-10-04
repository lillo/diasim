package core

// The semantics of a node event is the same in both engines: the handler
// runs (compute), then its outcome is logged and its actions are carried out
// (commit). This file holds that shared semantics; the engines differ only
// in how they order events and where they route the events they create.

// runtimeBuffer collects the actions a handler records on its node.
type runtimeBuffer struct{ actions []Action }

func (r *runtimeBuffer) AddAction(a Action) { r.actions = append(r.actions, a) }

// handled is the outcome of the compute phase of a node event.
type handled struct {
	cause   cause    // the node event, for the trace
	actions []Action // what the handler recorded
	// discarded says why no handler ran: a crashed node runs no algorithm
	// code, and a timer that was stopped, reset, or set before the node's
	// last restart does not fire.
	discarded string
}

// nextEvent numbers a node event in the node's own sequence (see Record).
func nextEvent(n *Node) cause {
	n.events++
	return cause{node: n.id, event: n.events}
}

// runHandler runs the handler of a start, message or tick event on n.
func runHandler(algo Algorithm, n *Node, ev *event, checkPayloads bool, log *Logger) handled {
	h := handled{cause: nextEvent(n)}
	switch {
	case n.crashed:
		h.discarded = "node crashed"
		return h
	case ev.Type == evTick && ev.RestartCount != n.restartCount:
		h.discarded = "set before restart"
		return h
	case ev.Type == evTick && ev.Timer != "":
		if fire, reason := timerDue(n, ev); !fire {
			h.discarded = reason
			return h
		}
	}
	buf := &runtimeBuffer{}
	n.runtime = buf
	n.now = ev.Time
	switch ev.Type {
	case evStart:
		algo.OnStart(n)
	case evMessage:
		if checkPayloads {
			checkPayload(log, h.cause, ev.Time, ev.Msg, "modified after send")
			algo.OnMessage(n, *ev.Msg)
			checkPayload(log, h.cause, ev.Time, ev.Msg, "modified by receiver")
		} else {
			algo.OnMessage(n, *ev.Msg)
		}
	case evTick:
		n.fired = ev.Timer
		algo.OnTick(n)
		n.fired = ""
		if next := rearm(n, ev); next != nil {
			buf.actions = append(buf.actions, *next)
		}
	}
	h.actions = buf.actions
	return h
}

// restartNode is the clean restart of a crashed node: empty state, restart
// count incremented (timers set before the crash will be discarded when they
// come due), then OnStart.
func restartNode(algo Algorithm, n *Node, t int64) handled {
	h := handled{cause: nextEvent(n)}
	n.restart()
	buf := &runtimeBuffer{}
	n.runtime = buf
	n.now = t
	algo.OnStart(n)
	h.actions = buf.actions
	return h
}

// checkPayload reports a payload that no longer matches the fingerprint
// taken when it was sent (SimConfig.CheckPayloadIsolation).
func checkPayload(log *Logger, c cause, t int64, msg *Message, reason string) {
	if fp := payloadFingerprint(msg.Payload); fp != msg.fingerprint {
		log.payloadMutated(c, t, msg, reason)
		msg.fingerprint = fp // report each change once
	}
}

// committer carries out the commit phase of node events for one engine.
type committer struct {
	log           *Logger
	topo          TopologyReader
	delay         DelayModel
	failed        map[[2]NodeID]bool
	adversary     ByzantineAdversary // nil if no Byzantine adversary is configured
	checkPayloads bool
	// schedule queues an event created by the commit (a message to deliver
	// or a timer to fire); the engine routes it.
	schedule func(ev *event)
	// replay, if set, gives the recorded delays instead of the delay model.
	replay *replayer
}

// commitNodeEvent logs the outcome of a start, message or tick event of node
// n at time t and carries out the actions its handler recorded. If the
// handler did not run, the event is logged as dropped or discarded.
func (c *committer) commitNodeEvent(t int64, n *Node, ev *event, h handled) {
	if h.discarded != "" {
		switch ev.Type {
		case evMessage:
			if ev.Msg != nil {
				c.log.msgDropped(h.cause, t, ev.Msg.id, ev.Msg.To, h.discarded)
			}
		case evTick:
			c.log.timerDiscarded(h.cause, t, ev.Timer, h.discarded)
		}
		return
	}
	switch ev.Type {
	case evStart:
		c.log.nodeStart(h.cause, t)
	case evMessage:
		if ev.Msg != nil {
			c.log.msgDeliver(h.cause, t, ev.Msg)
		}
	case evTick:
		c.log.timerFire(h.cause, t, ev.Timer)
	}
	c.applyActions(h.cause, t, n, h.actions)
}

// applyActions carries out the actions recorded by a handler of node n at
// time t. The sends of a Byzantine node go through the adversary first.
func (c *committer) applyActions(cs cause, t int64, n *Node, actions []Action) {
	from := n.id
	// Events created by the node carry their position in the canonical order.
	created := func(ev *event) *event {
		n.eventSeq++
		ev.CreatedAt, ev.Origin, ev.SeqNum = t, from, n.eventSeq
		return ev
	}
	if c.adversary != nil && n.byzantine {
		neighbors := c.topo.Neighbors(from)
		var intercepted []Action
		for _, a := range actions {
			if a.Type == ActionSend {
				modified := c.adversary.InterceptSend(from, a, neighbors, n.adversaryRand())
				for _, ma := range modified {
					c.log.byzantineSend(cs, t, ma.SendTo, ma.Payload)
				}
				intercepted = append(intercepted, modified...)
			} else {
				intercepted = append(intercepted, a)
			}
		}
		actions = intercepted
	}

	for _, a := range actions {
		switch a.Type {

		case ActionSend:
			to := a.SendTo
			n.sent++
			id := MsgID{From: from, Seq: n.sent}
			c.log.msgSend(cs, t, id, to, a.Payload)
			if !c.topo.HasEdge(from, to) {
				c.log.msgDropped(cs, t, id, to, "not a neighbor")
				continue
			}
			if c.failed[[2]NodeID{from, to}] {
				c.log.msgDropped(cs, t, id, to, "link failed")
				continue
			}
			if n.linkSent == nil {
				n.linkSent = make(map[NodeID]int64)
			}
			n.linkSent[to]++
			link := n.linkSent[to]
			var delay int64
			if c.replay != nil {
				d, why := c.replay.delay(from, to, link, a.Payload)
				if why != "" {
					if c.replay.diverge(why) {
						c.log.divergence(cs, t, why)
					}
					continue
				}
				delay = d
			} else if rd, ok := c.delay.(RandomDelay); ok {
				delay = rd.RandomDelay(n.delayRand(), from, to, a.Payload)
			} else {
				delay = c.delay.Delay(from, to, a.Payload)
			}
			if delay < 1 {
				delay = 1
			}
			deliverAt := t + delay
			msg := &Message{From: from, To: to, Payload: a.Payload, id: id}
			if c.checkPayloads {
				msg.fingerprint = payloadFingerprint(a.Payload)
			}
			c.schedule(created(&event{Time: deliverAt, Type: evMessage, NodeID: to, Msg: msg}))
			c.log.msgScheduled(cs, t, id, to, link, deliverAt, a.Payload)

		case actionOutput:
			c.commitOutput(cs, t, n, a)

		case actionNote:
			c.log.note(cs, t, a.Payload.(string))

		case actionStop:
			if !n.stopRequested {
				n.stopRequested = true
				c.log.stopRequest(cs, t)
			}

		case ActionSetTimer:
			delay := a.Delay
			if delay < 1 {
				delay = 1
			}
			fireAt := t + delay
			c.schedule(created(&event{Time: fireAt, Type: evTick, NodeID: from,
				RestartCount: n.restartCount, Timer: a.timer, TimerGen: a.timerGen}))
			c.log.timerSet(cs, t, a.timer, fireAt)
		}
	}
}
