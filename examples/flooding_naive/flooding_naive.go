// Package flooding_naive implements a simple flooding algorithm with no
// fault tolerance. A node receives a value and forwards it to all neighbors
// exactly once. There are no ACKs, no retries, and no mechanism to detect
// or recover from any type of failure.
//
// This is the simplest possible broadcast algorithm and serves as a baseline
// for comparison with fault-tolerant variants.
package flooding_naive

import (
	"fmt"

	"diasim/pkg/core"
	"diasim/pkg/outputs"
)

var (
	stateReceived = core.NewKey[bool]("naive_received")
	stateValue    = core.NewKey[any]("naive_value")
)

type Msg struct {
	Value any
}

func (m Msg) String() string {
	return fmt.Sprintf("NAIVE_FLOOD(%v)", m.Value)
}

type Algorithm struct {
	Initiator core.NodeID
	Value     any
}

func (a *Algorithm) OnStart(n *core.Node) {
	if n.ID() == a.Initiator {
		stateReceived.Set(n, true)
		stateValue.Set(n, a.Value)
		outputs.Deliver.Emit(n, a.Value)
		n.Broadcast(Msg{Value: a.Value})
	}
}

func (a *Algorithm) OnMessage(n *core.Node, msg core.Message) {
	payload, ok := msg.Payload.(Msg)
	if !ok {
		return
	}

	if stateReceived.Get(n) {
		return // already received, ignore
	}

	stateReceived.Set(n, true)
	stateValue.Set(n, payload.Value)
	outputs.Deliver.Emit(n, payload.Value)

	// Forward to all neighbors except sender.
	n.Broadcast(Msg{Value: payload.Value}, msg.From)
}

func (a *Algorithm) OnTick(n *core.Node) {
	// No timers used.
}

// ── Verification helpers ─────────────────────────────────────────────────────

func Received(sim *core.Simulator, id core.NodeID) bool {
	return stateReceived.Get(sim.Inspect(id))
}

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
