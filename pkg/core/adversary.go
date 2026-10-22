package core

import "iter"

// The adversary (roadmap item C3, specification in §3.0-bis of the roadmap).
//
// One adversary governs all corrupted nodes — its puppets — with a shared
// memory: coalitions coordinate (an equivocation split the same way by every
// puppet), and the adversary can react to the whole run (corrupt the node
// that becomes leader). The events of a corrupted node go to the adversary,
// not to the algorithm; the adversary decides what the node does, possibly
// starting from what the correct algorithm would do (Puppet.Honest).
//
// Ready-made adversaries and strategies are in package adversary.

// Adversary is the attacker of a run (SimConfig.Byzantine.Adversary).
type Adversary interface {
	// Start is called once, before the run, after the initial coalition
	// (ByzantineConfig) has been corrupted. It opens a run: an adversary
	// that keeps state resets it here, so that the same value can serve
	// another run.
	Start(ctl Control)
	// OnEvent is called for every event of a corrupted node: its start, a
	// message delivered to it, a timer that fires.
	OnEvent(p *Puppet, ev Event)
	// OnSend is called for every message of the run when it is sent, before
	// any node receives it (rushing), and decides its fate.
	OnSend(ctl Control, m InFlight) Fate
	// OnInstant is called after every instant, for adaptive decisions.
	OnInstant(ctl Control)
}

// EventKind is the kind of a node event.
type EventKind uint8

// The kinds of node events.
const (
	// EventStart: the node starts or restarts (OnStart).
	EventStart EventKind = iota + 1
	// EventMessage: a message is delivered (OnMessage); Event.Msg is set.
	EventMessage
	// EventTick: a timer fires (OnTick); Event.Timer is set.
	EventTick
)

// Event is an event of a corrupted node.
type Event struct {
	// Kind is the kind of event.
	Kind  EventKind
	Msg   Message // EventMessage
	Timer string  // EventTick: the declared timer that fired ("" if anonymous)
}

// Puppet is a corrupted node in the hands of the adversary, during one of
// its events.
type Puppet struct {
	n      *Node
	algo   Algorithm
	ev     *event
	out    *runtimeBuffer
	honest []Action
	ran    bool
	check  bool
	log    *Logger
	cause  cause
}

// ID returns the identity of the corrupted node.
func (p *Puppet) ID() NodeID { return p.n.id }

// Now returns the time of the event.
func (p *Puppet) Now() int64 { return p.n.now }

// Neighbors returns the neighbours of the corrupted node.
func (p *Puppet) Neighbors() iter.Seq[NodeID] { return p.n.Neighbors() }

// Rand returns the node's adversary stream, derived from the seed like every
// stream of the run.
func (p *Puppet) Rand() *Rand { return p.n.adversaryRand() }

// State returns the corrupted node's state, read-only, to read with the
// algorithm's variables: the adversary knows everything about its puppets.
// It cannot write it: what a puppet does is decided by the adversary anyway,
// and state of its own the adversary keeps in itself.
func (p *Puppet) State() NodeView { return NodeView{p.n} }

// Honest runs the correct algorithm on the event and returns the actions it
// records, without performing them: the adversary decides what to do with
// them (perform, drop, modify). The algorithm's state is updated as usual.
// It runs the algorithm once; later calls return the same actions.
func (p *Puppet) Honest() []Action {
	if !p.ran {
		p.ran = true
		tmp := &runtimeBuffer{}
		p.n.runtime = tmp
		switch p.ev.Type {
		case evStart:
			p.algo.OnStart(p.n)
		case evMessage:
			if p.check {
				checkPayload(p.log, p.cause, p.ev.Time, p.ev.Msg, "modified after send")
				p.algo.OnMessage(p.n, *p.ev.Msg)
				checkPayload(p.log, p.cause, p.ev.Time, p.ev.Msg, "modified by receiver")
			} else {
				p.algo.OnMessage(p.n, *p.ev.Msg)
			}
		case evTick:
			p.algo.OnTick(p.n)
		}
		p.n.runtime = p.out
		p.honest = tmp.actions
	}
	return append([]Action(nil), p.honest...)
}

// Perform carries out actions (sends, timers, outputs) as the corrupted
// node.
func (p *Puppet) Perform(a ...Action) { p.out.actions = append(p.out.actions, a...) }

// Send sends payload as the corrupted node.
func (p *Puppet) Send(to NodeID, payload any) {
	p.Perform(Action{typ: ActionSend, to: to, payload: payload})
}

// Name returns the name of the corrupted node.
func (p *Puppet) Name() string { return p.n.Name() }

// NameOf returns the name of node id.
func (p *Puppet) NameOf(id NodeID) string { return p.n.NameOf(id) }

// Multicast sends payload to each of the listed nodes, as the corrupted
// node.
func (p *Puppet) Multicast(payload any, to ...NodeID) {
	for _, id := range to {
		p.Send(id, payload)
	}
}

// SetTimer sets an anonymous timer of the corrupted node: the adversary's
// OnEvent receives its tick after delay (at least 1).
func (p *Puppet) SetTimer(delay int64) {
	p.Perform(Action{typ: ActionSetTimer, delay: max(delay, 1)})
}

// Broadcast sends payload to every neighbour except the ones listed.
func (p *Puppet) Broadcast(payload any, except ...NodeID) {
	for nb := range p.Neighbors() {
		if !containsID(except, nb) {
			p.Send(nb, payload)
		}
	}
}

// IsSend reports whether the action sends a message.
func (a Action) IsSend() bool { return a.typ == ActionSend }

// WithPayload returns the action with another payload.
func (a Action) WithPayload(p any) Action { a.payload = p; return a }

// WithTo returns the action with another destination.
func (a Action) WithTo(to NodeID) Action { a.to = to; return a }
