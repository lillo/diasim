package core

import "math/rand"

// The semantics of a node event is the same in both engines: the handler
// runs (compute), then its outcome is logged and its actions are carried out
// (commit). This file holds that shared semantics; the engines differ only
// in how they order events and where they route the events they create.

// runtimeBuffer collects the actions a handler records on its node.
type runtimeBuffer struct{ actions []Action }

func (r *runtimeBuffer) AddAction(a Action) { r.actions = append(r.actions, a) }

// runHandler runs the handler of a start, message or tick event on n and
// returns the actions it recorded. When no handler may run, discarded says
// why: a crashed node runs no algorithm code, and a timer set before the
// node's last restart does not fire.
func runHandler(algo Algorithm, n *Node, ev *event, checkPayloads bool, log *Logger) (actions []Action, discarded string) {
	if n.crashed {
		return nil, "node crashed"
	}
	if ev.Type == evTick && ev.RestartCount != n.restartCount {
		return nil, "set before restart"
	}
	if ev.Type == evTick && ev.Timer != "" {
		if fire, reason := timerDue(n, ev); !fire {
			return nil, reason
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
			checkPayload(log, ev.Time, ev.Msg, "modified after send")
			algo.OnMessage(n, *ev.Msg)
			checkPayload(log, ev.Time, ev.Msg, "modified by receiver")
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
	return buf.actions, ""
}

// restartNode is the clean restart of a crashed node: empty state, restart
// count incremented (timers set before the crash will be discarded when they
// come due), then OnStart. It returns the actions OnStart recorded.
func restartNode(algo Algorithm, n *Node, t int64) []Action {
	n.restart()
	buf := &runtimeBuffer{}
	n.runtime = buf
	n.now = t
	algo.OnStart(n)
	return buf.actions
}

// checkPayload reports a payload that no longer matches the fingerprint
// taken when it was sent (SimConfig.CheckPayloadIsolation).
func checkPayload(log *Logger, t int64, msg *Message, reason string) {
	if fp := payloadFingerprint(msg.Payload); fp != msg.fingerprint {
		log.payloadMutated(t, msg.From, msg.To, reason)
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
	rng           *rand.Rand         // the adversary's random stream
	checkPayloads bool
	// schedule queues an event created by the commit (a message to deliver
	// or a timer to fire); the engine routes it.
	schedule func(ev *event)
}

// commitNodeEvent logs the outcome of a start, message or tick event of node
// n at time t and carries out the actions its handler recorded. If the
// handler did not run, the event is logged as dropped or discarded.
func (c *committer) commitNodeEvent(t int64, n *Node, ev *event, actions []Action, discarded string) {
	typ, msg, timer := ev.Type, ev.Msg, ev.Timer
	if discarded != "" {
		switch typ {
		case evMessage:
			if msg != nil {
				c.log.msgDropped(t, msg.From, msg.To, discarded)
			}
		case evTick:
			c.log.timerDiscarded(t, n.id, timer, discarded)
		}
		return
	}
	switch typ {
	case evStart:
		c.log.nodeStart(t, n.id)
	case evMessage:
		if msg != nil {
			c.log.msgDeliver(t, msg.From, msg.To, msg.Payload)
		}
	case evTick:
		c.log.timerFire(t, n.id, timer)
	}
	c.applyActions(t, n, actions)
}

// applyActions carries out the actions recorded by a handler of node n at
// time t. The sends of a Byzantine node go through the adversary first.
func (c *committer) applyActions(t int64, n *Node, actions []Action) {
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
				modified := c.adversary.InterceptSend(from, a, neighbors, c.rng)
				for _, ma := range modified {
					c.log.byzantineSend(t, from, ma.SendTo, ma.Payload)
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
			c.log.msgSend(t, from, to, a.Payload)
			if !c.topo.HasEdge(from, to) {
				c.log.msgDropped(t, from, to, "not a neighbor")
				continue
			}
			if c.failed[[2]NodeID{from, to}] {
				c.log.msgDropped(t, from, to, "link failed")
				continue
			}
			delay := c.delay.Delay(from, to, a.Payload)
			if delay < 1 {
				delay = 1
			}
			deliverAt := t + delay
			msg := &Message{From: from, To: to, Payload: a.Payload}
			if c.checkPayloads {
				msg.fingerprint = payloadFingerprint(a.Payload)
			}
			c.schedule(created(&event{Time: deliverAt, Type: evMessage, NodeID: to, Msg: msg}))
			c.log.msgScheduled(t, from, to, deliverAt, a.Payload)

		case ActionSetTimer:
			delay := a.Delay
			if delay < 1 {
				delay = 1
			}
			fireAt := t + delay
			c.schedule(created(&event{Time: fireAt, Type: evTick, NodeID: from,
				RestartCount: n.restartCount, Timer: a.timer, TimerGen: a.timerGen}))
			c.log.timerSet(t, from, a.timer, fireAt)
		}
	}
}
