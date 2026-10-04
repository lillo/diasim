package flooding

import (
	"fmt"

	"diasim/pkg/core"
	"diasim/pkg/outputs"
)

var (
	stateReceived = core.NewKey[bool]("flood_received")

	stateValue = core.NewKey[any]("flood_value")

	stateForwarded = core.NewKeyWith("flood_forwarded", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })

	statePending = core.NewKeyWith("flood_pending", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
)

const retryInterval = 5

// retry fires every retryInterval while some neighbour has not acknowledged
// the value. A single timer per node: forwarding to more neighbours does not
// start a second chain of retransmissions.
var retry = core.NewTimer("retry")

type msgKind string

const (
	kindFlood msgKind = "FLOOD"
	kindAck   msgKind = "ACK"
	kindHello msgKind = "HELLO"
)

type Msg struct {
	Kind  msgKind
	Value any
}

func (m Msg) String() string {
	switch m.Kind {
	case kindAck:
		return "FLOOD_ACK"
	case kindHello:
		return "FLOOD_HELLO"
	default:
		return fmt.Sprintf("FLOOD(%v)", m.Value)
	}
}

type Algorithm struct {
	Initiator core.NodeID

	Value any
}

func (a *Algorithm) OnStart(n *core.Node) {
	if n.ID() == a.Initiator {
		stateReceived.Set(n, true)
		stateValue.Set(n, a.Value)
		outputs.Deliver.Emit(n, a.Value)
		a.floodToNeighbors(n, "", a.Value)
		return
	}

	n.Broadcast(Msg{Kind: kindHello})
}

func (a *Algorithm) OnMessage(n *core.Node, msg core.Message) {
	payload, ok := msg.Payload.(Msg)
	if !ok {
		return
	}

	switch payload.Kind {

	case kindFlood:
		a.handleFlood(n, msg.From, payload.Value)

	case kindAck:
		a.handleAck(n, msg.From)

	case kindHello:
		a.handleHello(n, msg.From)
	}
}

func (a *Algorithm) OnTick(n *core.Node) {
	pending := statePending.Get(n)
	if len(pending) == 0 {
		return
	}

	// Retransmit in neighbor order, not by ranging over the map: Go's map
	// iteration order is random, and the order of sends decides which delay
	// each message draws, so the run would not be reproducible.
	v := stateValue.Get(n)
	for _, nb := range n.Neighbors() {
		if pending[nb] {
			n.Send(nb, Msg{Kind: kindFlood, Value: v})
		}
	}
	retry.Start(n, retryInterval)
}

func (a *Algorithm) handleFlood(n *core.Node, from core.NodeID, value any) {
	n.Send(from, Msg{Kind: kindAck})

	if stateReceived.Get(n) {
		return
	}

	stateReceived.Set(n, true)
	stateValue.Set(n, value)
	outputs.Deliver.Emit(n, value)
	a.floodToNeighbors(n, from /* exclude sender */, value)
}

func (a *Algorithm) handleAck(n *core.Node, from core.NodeID) {
	delete(statePending.Get(n), from)
}

func (a *Algorithm) handleHello(n *core.Node, from core.NodeID) {
	if !stateReceived.Get(n) {
		return
	}

	pending := statePending.Get(n)
	if pending[from] {
		return
	}

	n.Send(from, Msg{Kind: kindFlood, Value: stateValue.Get(n)})

	stateForwarded.Get(n)[from] = true
	pending[from] = true
	if !retry.Pending(n) {
		retry.Start(n, retryInterval)
	}
}

func (a *Algorithm) floodToNeighbors(n *core.Node, exclude core.NodeID, value any) {
	forwarded := stateForwarded.Get(n)
	pending := statePending.Get(n)

	sent := false
	for _, nb := range n.Neighbors() {
		if nb == exclude || forwarded[nb] {
			continue
		}
		n.Send(nb, Msg{Kind: kindFlood, Value: value})
		forwarded[nb] = true
		pending[nb] = true
		sent = true
	}

	if sent && !retry.Pending(n) {
		retry.Start(n, retryInterval)
	}
}

// ── verification helpers (used in tests) ─────────────────────────────────────

// AllReceived returns true if every non-crashed node in ids has received the
// flooded value.  Permanently crashed nodes are excluded from the check.
func AllReceived(sim *core.Simulator, ids []core.NodeID) bool {
	for _, id := range ids {
		view := sim.Inspect(id)
		if !view.Exists() || sim.IsCrashed(id) {
			continue
		}
		if !stateReceived.Get(view) {
			return false
		}
	}
	return true
}

// Received returns whether node id has received the flooded value.
func Received(sim *core.Simulator, id core.NodeID) bool {
	return stateReceived.Get(sim.Inspect(id))
}

// ReceivedValue returns the value received by the node, if any.
func ReceivedValue(sim *core.Simulator, id core.NodeID) (any, bool) {
	view := sim.Inspect(id)
	return stateValue.Get(view), stateValue.Has(view)
}

// CountCorrectDeliveries returns how many non-crashed, non-Byzantine nodes
// received the correct value.
func CountCorrectDeliveries(sim *core.Simulator, ids []core.NodeID, expectedValue any) (delivered, total int) {
	for _, id := range ids {
		view := sim.Inspect(id)
		if !view.Exists() || !sim.IsCorrect(id) {
			continue
		}
		total++
		if stateValue.Has(view) && stateValue.Get(view) == expectedValue {
			delivered++
		}
	}
	return
}
