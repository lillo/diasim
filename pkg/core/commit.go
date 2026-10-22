package core

// The semantics of a node event: the handler runs (compute), then its
// outcome is logged and its actions are carried out (commit).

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

// handlers runs the handlers of node events: the algorithm's, or, for a
// corrupted node, the adversary's.
type handlers struct {
	// buf collects the actions of the handlers of one batch, each handler
	// taking the part it recorded; it is emptied before the next batch.
	buf           runtimeBuffer
	algo          Algorithm
	adv           Adversary // nil: no adversary
	checkPayloads bool
	log           *Logger
	// learn, if set, tells the adversary's runtime what its puppets receive.
	learn func(payload any)
}

// newBatch empties the action buffer: the actions of the previous batch
// have all been committed.
func (hd *handlers) newBatch() {
	clear(hd.buf.actions) // drop the payloads, for the GC
	hd.buf.actions = hd.buf.actions[:0]
}

// recorded returns the actions recorded in the buffer from start on, as a
// slice of their own: later handlers of the batch append after them.
func (hd *handlers) recorded(start int) []Action {
	return hd.buf.actions[start:len(hd.buf.actions):len(hd.buf.actions)]
}

// run runs the handler of a start, message or tick event on n.
func (hd *handlers) run(n *Node, ev *event) handled {
	h := handled{cause: nextEvent(n)}
	switch {
	case n.crashed:
		h.discarded = "node crashed"
		return h
	case ev.Type == evTick && ev.restartCount() != n.restartCount:
		h.discarded = "set before restart"
		return h
	case ev.Type == evTick && ev.timer() != nil:
		if fire, reason := timerDue(n, ev); !fire {
			h.discarded = reason
			return h
		}
	}
	buf, start := &hd.buf, len(hd.buf.actions)
	n.runtime = buf
	n.now = ev.Time
	if ev.Type == evTick {
		n.fired = ev.timer()
	}
	if hd.puppet(n) {
		hd.onEvent(n, ev, buf, h.cause)
	} else {
		switch ev.Type {
		case evStart:
			hd.algo.OnStart(n)
		case evMessage:
			if hd.checkPayloads {
				checkPayload(hd.log, h.cause, ev.Time, ev.Msg, "modified after send")
				hd.algo.OnMessage(n, *ev.Msg)
				checkPayload(hd.log, h.cause, ev.Time, ev.Msg, "modified by receiver")
			} else {
				hd.algo.OnMessage(n, *ev.Msg)
			}
		case evTick:
			hd.algo.OnTick(n)
		}
	}
	if ev.Type == evTick {
		n.fired = nil
		if next := rearm(n, ev); next != nil {
			buf.actions = append(buf.actions, *next)
		}
	}
	h.actions = hd.recorded(start)
	return h
}

// puppet reports whether n's events go to the adversary.
func (hd *handlers) puppet(n *Node) bool { return hd.adv != nil && n.byzantine }

// onEvent hands an event of a corrupted node to the adversary.
func (hd *handlers) onEvent(n *Node, ev *event, buf *runtimeBuffer, cs cause) {
	p := &Puppet{n: n, algo: hd.algo, ev: ev, out: buf, check: hd.checkPayloads, log: hd.log, cause: cs}
	e := Event{Timer: ev.timer().String()}
	switch ev.Type {
	case evStart:
		e.Kind = EventStart
	case evMessage:
		e.Kind, e.Msg = EventMessage, *ev.Msg
		if hd.learn != nil {
			hd.learn(ev.Msg.Payload)
		}
	case evTick:
		e.Kind = EventTick
	}
	hd.adv.OnEvent(p, e)
}

// restart is the clean restart of a crashed node: empty state, restart
// count incremented (timers set before the crash will be discarded when they
// come due), then its start event.
func (hd *handlers) restart(n *Node, t int64) handled {
	h := handled{cause: nextEvent(n)}
	n.restart()
	buf, start := &hd.buf, len(hd.buf.actions)
	n.runtime = buf
	n.now = t
	if hd.puppet(n) {
		hd.onEvent(n, &event{Time: t, Type: evStart, NodeID: n.id}, buf, h.cause)
	} else {
		hd.algo.OnStart(n)
	}
	h.actions = hd.recorded(start)
	return h
}

// checkPayload reports a payload that no longer matches the fingerprint
// taken when it was sent (SimConfig.CheckPayloadIsolation).
func checkPayload(log *Logger, c cause, t int64, msg *Message, reason string) {
	if fp := payloadFingerprint(msg.Payload); fp != msg.fingerprint() {
		log.payloadMutated(c, t, msg, reason)
		msg.setFingerprint(fp) // report each change once
	}
}

// committer carries out the commit phase of node events.
type committer struct {
	nodes         Nodes
	log           *Logger
	topo          TopologyReader
	delay         DelayModel
	failed        map[[2]NodeID]bool
	adversary     Adversary // nil if no adversary is configured
	checkPayloads bool
	// schedule queues an event created by the commit (a message to deliver
	// or a timer to fire).
	schedule func(ev *event)
	// replay, if set, gives the recorded delays instead of the delay model.
	replay *replayer
	// loss decides lost messages (SimConfig.Loss); adv is the global
	// adversary's runtime.
	loss LossModel
	adv  *advRuntime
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
			c.log.timerDiscarded(h.cause, t, ev.timer().String(), h.discarded)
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
		c.log.timerFire(h.cause, t, ev.timer().String())
	}
	c.applyActions(h.cause, t, n, h.actions)
}

// applyActions carries out the actions recorded by a handler of node n at
// time t.
func (c *committer) applyActions(cs cause, t int64, n *Node, actions []Action) {
	from := n.id
	// Events created by the node carry their position in the canonical order.
	created := func(ev *event) *event {
		n.eventSeq++
		ev.CreatedAt, ev.Origin, ev.SeqNum = t, from, n.eventSeq
		return ev
	}
	// Every send of a corrupted node is the adversary's.
	if c.adversary != nil && n.byzantine {
		for _, a := range actions {
			if a.IsSend() {
				c.log.byzantineSend(cs, t, a.to, a.payload)
			}
		}
	}

	for _, a := range actions {
		switch a.typ {

		case ActionSend:
			to := a.to
			n.sent++
			id := MsgID{From: from, Seq: n.sent}
			c.log.msgSend(cs, t, id, to, a.payload)
			if !c.nodes.Has(to) {
				c.log.msgDropped(cs, t, id, to, "no such node")
				continue
			}
			if !c.topo.HasEdge(from, to) {
				c.log.msgDropped(cs, t, id, to, "not a neighbor")
				continue
			}
			if c.failed[[2]NodeID{from, to}] {
				c.log.msgDropped(cs, t, id, to, "link failed")
				continue
			}
			if c.loss != nil && c.loss.Lost(n.lossRand(), from, to, a.payload) {
				c.log.msgDropped(cs, t, id, to, "lost")
				continue
			}
			link := n.linkSent.next(to)
			var delay int64
			if c.replay != nil {
				d, why := c.replay.delay(from, to, link, a.payload)
				if why != "" {
					if c.replay.diverge(why) {
						c.log.divergence(cs, t, why)
					}
					continue
				}
				delay = d
			} else if rd, ok := c.delay.(RandomDelay); ok {
				delay = rd.RandomDelay(n.delayRand(), from, to, a.payload)
			} else {
				delay = c.delay.Delay(from, to, a.payload)
			}
			if delay < 1 {
				delay = 1
			}
			if c.adv != nil {
				msg := Message{From: from, To: to, Payload: a.payload, id: id, origin: from}
				deliveries := c.adv.onSend(cs, t, n, &msg, delay)
				if len(deliveries) == 0 {
					c.log.msgDropped(cs, t, id, to, "adversary")
				}
				for _, d := range deliveries {
					m := msg
					m.To, m.Payload = d.to, d.payload
					if d.how != "" {
						m.setHow(d.how)
					}
					if c.checkPayloads {
						m.setFingerprint(payloadFingerprint(m.Payload))
					}
					at := later(t, d.delay)
					c.schedule(created(newMessageEvent(at, m)))
					c.log.msgScheduled(cs, t, id, d.to, link, at, d.payload)
				}
				continue
			}
			deliverAt := later(t, delay)
			msg := Message{From: from, To: to, Payload: a.payload, id: id, origin: from}
			if c.checkPayloads {
				msg.setFingerprint(payloadFingerprint(a.payload))
			}
			c.schedule(created(newMessageEvent(deliverAt, msg)))
			c.log.msgScheduled(cs, t, id, to, link, deliverAt, a.payload)

		case actionOutput:
			c.commitOutput(cs, t, n, a)

		case actionNote:
			c.log.note(cs, t, a.payload.(string))

		case actionStop:
			if !n.stopRequested {
				n.stopRequested = true
				c.log.stopRequest(cs, t)
			}

		case ActionSetTimer:
			delay := a.delay
			if delay < 1 {
				delay = 1
			}
			fireAt := later(t, delay)
			c.schedule(created(&event{Time: fireAt, Type: evTick, NodeID: from,
				extra: &eventExtra{restartCount: n.restartCount, timer: a.timer, timerGen: a.timerGen}}))
			c.log.timerSet(cs, t, a.timer.String(), fireAt)
		}
	}
}
