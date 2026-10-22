// Package ackflood implements flooding with acknowledgements and
// retransmission: the initiator broadcasts a value over an arbitrary
// connected network, and every node forwards it once to each neighbour and
// retransmits it until that neighbour acknowledges it.
//
//   - FLOOD(v): on the first FLOOD a node delivers v and forwards FLOOD(v) to
//     every neighbour except the sender; every FLOOD is acknowledged.
//   - ACK: the neighbour has the value; no more retransmissions to it.
//   - Every RetryInterval a node retransmits FLOOD(v) to the neighbours that
//     have not acknowledged it yet.
//   - A node that restarts with the value sends FLOOD(v) to every neighbour
//     again: which of them acknowledged it was volatile, lost in the crash.
//   - HELLO: a node that starts or restarts without the value asks its
//     neighbours for it; a neighbour that has it sends FLOOD(v).
//
// Guarantees, with crash-recovery faults and lossy links, if the network of
// the nodes that eventually stay up is connected: every such node delivers
// the initiator's value (validity), exactly once (no duplication), and
// nothing else (integrity).
//
// Assumptions: node crashes with recovery; message losses and link failures
// (the retransmissions cover them); no Byzantine node — any node can inject
// a value of its own, and a node that has delivered never changes its mind.
// What a node has delivered is on stable storage: after a restart it does
// not deliver again, and it answers HELLO from its neighbours.
//
// Limits: a node retransmits forever to a neighbour that never acknowledges
// (crashed permanently, or Byzantine and silent), so a run under such faults
// needs a horizon (SimConfig.MaxTime). Messages are O(edges) plus the
// retransmissions.
//
// Output: outputs.Deliver with the delivered value.
package ackflood

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
)

// ── Messages ─────────────────────────────────────────────────────────────────

// Kind is the kind of a message.
type Kind string

// The kinds of messages.
const (
	Flood Kind = "FLOOD"
	Ack   Kind = "ACK"
	Hello Kind = "HELLO"
)

// Msg is a message of the protocol; Value is set for Flood only.
type Msg struct {
	Kind  Kind
	Value any
}

func (m Msg) String() string {
	switch m.Kind {
	case Ack:
		return "FLOOD_ACK"
	case Hello:
		return "FLOOD_HELLO"
	default:
		return fmt.Sprintf("FLOOD(%v)", m.Value)
	}
}

// ── State ────────────────────────────────────────────────────────────────────

var (
	// On stable storage: the node delivered, and what.
	stateReceived = core.NewStableVar[bool]("received")
	stateValue    = core.NewStableVar[any]("value")

	// Volatile: the neighbours already sent the value, and those that have
	// not acknowledged it yet.
	stateForwarded = core.NewVarWith("forwarded", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
	statePending   = core.NewVarWith("pending", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
)

// retry fires every RetryInterval while some neighbour has not acknowledged
// the value. One timer per node: forwarding to more neighbours does not
// start a second chain of retransmissions.
var retry = core.NewTimer("retry")

// ── Algorithm ────────────────────────────────────────────────────────────────

// Algorithm is flooding with acknowledgements.
type Algorithm struct {
	// Initiator broadcasts Value.
	Initiator core.NodeID
	Value     any
	// RetryInterval is the period of the retransmissions (default 5). It
	// should exceed the longest round trip, twice the largest delay: a
	// shorter one retransmits messages whose acknowledgement is still on
	// its way (lesson 5 of the tutorial, "How long to wait").
	RetryInterval int64
}

func (a *Algorithm) retryInterval() int64 {
	if a.RetryInterval > 0 {
		return a.RetryInterval
	}
	return 5
}

func (a *Algorithm) OnStart(n *core.Node) {
	if n.ID() == a.Initiator {
		a.deliver(n, a.Value)
	}
	if stateReceived.Get(n) {
		// The initiator at the start, or a node that has the value after a
		// restart: which neighbours acknowledged it was lost in the crash,
		// so it sends the value to all of them.
		a.forward(n, core.NoNode, stateValue.Get(n))
		return
	}
	n.Broadcast(Msg{Kind: Hello})
}

func (a *Algorithm) OnMessage(n *core.Node, msg core.Message) {
	m, ok := msg.Payload.(Msg)
	if !ok {
		return
	}
	switch m.Kind {
	case Flood:
		n.Send(msg.From, Msg{Kind: Ack})
		if !stateReceived.Get(n) {
			a.deliver(n, m.Value)
			a.forward(n, msg.From, m.Value)
		}
	case Ack:
		delete(statePending.Get(n), msg.From)
	case Hello:
		if stateReceived.Get(n) && !statePending.Get(n)[msg.From] {
			stateForwarded.Get(n)[msg.From] = false
			a.forward(n, core.NoNode, stateValue.Get(n), msg.From)
		}
	}
}

func (a *Algorithm) OnTick(n *core.Node) {
	if !retry.Fired(n) {
		return
	}
	pending := statePending.Get(n)
	if len(pending) == 0 {
		return
	}
	// Retransmit in neighbour order, not by ranging over the map: Go's map
	// iteration order is random, and the order of sends decides which delay
	// each message draws, so the run would not be reproducible.
	v := stateValue.Get(n)
	for nb := range n.Neighbors() {
		if pending[nb] {
			n.Send(nb, Msg{Kind: Flood, Value: v})
		}
	}
	retry.Start(n, a.retryInterval())
}

// deliver delivers v once (on stable storage: also across restarts).
func (a *Algorithm) deliver(n *core.Node, v any) {
	if stateReceived.Get(n) {
		return
	}
	stateReceived.Set(n, true)
	stateValue.Set(n, v)
	outputs.Deliver.Emit(n, v)
}

// forward sends FLOOD(v) to the given neighbours (every neighbour if none
// is given) not already sent it, except exclude, and waits for their ACKs.
func (a *Algorithm) forward(n *core.Node, exclude core.NodeID, v any, to ...core.NodeID) {
	if len(to) == 0 {
		to = slices.Collect(n.Neighbors())
	}
	forwarded, pending := stateForwarded.Get(n), statePending.Get(n)
	sent := false
	for _, nb := range to {
		if nb == exclude || forwarded[nb] {
			continue
		}
		n.Send(nb, Msg{Kind: Flood, Value: v})
		forwarded[nb] = true
		pending[nb] = true
		sent = true
	}
	if sent && !retry.Pending(n) {
		retry.Start(n, a.retryInterval())
	}
}

// ── Oracles ──────────────────────────────────────────────────────────────────

// AllReceived reports whether every node in ids that is not crashed has
// delivered.
func AllReceived(sim *core.Simulator, ids []core.NodeID) bool {
	for _, id := range ids {
		if !sim.IsCrashed(id) && !Received(sim, id) {
			return false
		}
	}
	return true
}

// Received reports whether node id delivered.
func Received(sim *core.Simulator, id core.NodeID) bool {
	return stateReceived.Get(sim.Inspect(id))
}

// ReceivedValue returns the value node id delivered, if any.
func ReceivedValue(sim *core.Simulator, id core.NodeID) (any, bool) {
	view := sim.Inspect(id)
	return stateValue.Get(view), stateReceived.Get(view)
}

// CountCorrectDeliveries returns how many of the nodes up at the end
// (Simulator.IsUp: the specification is a crash-recovery one) delivered the
// expected value (equal in type and content), out of those nodes.
func CountCorrectDeliveries(sim *core.Simulator, ids []core.NodeID, expected any) (delivered, total int) {
	for _, id := range ids {
		if !sim.IsUp(id) {
			continue
		}
		total++
		if v, ok := ReceivedValue(sim, id); ok && reflect.DeepEqual(v, expected) {
			delivered++
		}
	}
	return
}
