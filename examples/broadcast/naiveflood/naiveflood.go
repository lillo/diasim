// Package naiveflood implements naive flooding, the simplest broadcast: the
// initiator sends a value to its neighbours, and every node, on the first
// copy it receives, delivers it and forwards it to every neighbour except
// the sender. No acknowledgements, no retransmissions.
//
// Guarantees, on a reliable network (no losses, no crashes) that is
// connected: every node delivers the initiator's value (validity), exactly
// once (no duplication). With n nodes and e links it sends at most 2e
// messages.
//
// Limits — it is the baseline the other broadcasts improve on:
//   - a lost message, or a node that is down when the value goes by, may
//     leave nodes without the value permanently: nothing is retransmitted;
//   - a Byzantine node can forward a value of its own, and the nodes it
//     reaches first deliver it (no integrity).
//
// What a node has delivered is on stable storage: after a restart it does
// not deliver again (but, as said, it does not ask for a value it missed).
//
// Output: outputs.Deliver with the delivered value.
package naiveflood

import (
	"fmt"
	"reflect"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
)

// Msg carries the flooded value.
type Msg struct {
	Value any
}

func (m Msg) String() string { return fmt.Sprintf("NAIVE_FLOOD(%v)", m.Value) }

// On stable storage: the node delivered, and what.
var (
	stateReceived = core.NewStableVar[bool]("naive_received")
	stateValue    = core.NewStableVar[any]("naive_value")
)

// Algorithm is naive flooding.
type Algorithm struct {
	// Initiator broadcasts Value.
	Initiator core.NodeID
	Value     any
}

func (a *Algorithm) OnStart(n *core.Node) {
	if n.ID() == a.Initiator && !stateReceived.Get(n) {
		deliver(n, a.Value)
		n.Broadcast(Msg{Value: a.Value})
	}
}

func (a *Algorithm) OnMessage(n *core.Node, msg core.Message) {
	m, ok := msg.Payload.(Msg)
	if !ok || stateReceived.Get(n) {
		return
	}
	deliver(n, m.Value)
	n.Broadcast(Msg{Value: m.Value}, msg.From) // to every neighbour but the sender
}

func (a *Algorithm) OnTick(*core.Node) {}

func deliver(n *core.Node, v any) {
	stateReceived.Set(n, true)
	stateValue.Set(n, v)
	outputs.Deliver.Emit(n, v)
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

// CountCorrectDeliveries returns how many correct nodes delivered the
// expected value (equal in type and content), out of the correct nodes.
func CountCorrectDeliveries(sim *core.Simulator, ids []core.NodeID, expected any) (delivered, total int) {
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		total++
		if v, ok := ReceivedValue(sim, id); ok && reflect.DeepEqual(v, expected) {
			delivered++
		}
	}
	return
}
