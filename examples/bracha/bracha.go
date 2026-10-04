// Package bracha implements Bracha's Reliable Broadcast algorithm for the
// DIASIM simulator.
//
// Bracha's algorithm guarantees reliable broadcast in the presence of up to
// f < n/3 Byzantine nodes. It operates in three phases:
//
//  1. SEND: The broadcaster sends the value to all nodes.
//  2. ECHO: Upon receiving SEND from the broadcaster, each node echoes
//     the value to all nodes.
//  3. READY: When a node receives enough ECHOs (quorum threshold), it sends
//     READY to all nodes. Also triggered by receiving f+1 READY messages.
//  4. DELIVER: When a node receives 2f+1 READY messages, it delivers the value.
//
// The algorithm ensures:
//   - Validity: if the broadcaster is correct, all correct nodes deliver the value.
//   - Agreement: if any correct node delivers v, all correct nodes deliver v.
//   - Integrity: each correct node delivers at most one value.
//
// The parameter f (max Byzantine faults) is provided in the configuration.
// The algorithm requires n > 3f to guarantee correctness.
package bracha

import (
	"fmt"

	"diasim/pkg/core"
	"diasim/pkg/outputs"
)

// ── Message types ────────────────────────────────────────────────────────────

type msgKind string

const (
	kindSend  msgKind = "SEND"
	kindEcho  msgKind = "ECHO"
	kindReady msgKind = "READY"
)

type Msg struct {
	Kind  msgKind
	Value any
}

func (m Msg) String() string {
	return fmt.Sprintf("BRACHA_%s(%v)", m.Kind, m.Value)
}

// ── State keys ───────────────────────────────────────────────────────────────

// votes records, for each value (as valueKey), the nodes that sent it. The
// values are keyed by string because any is not comparable for map keys in
// all cases.
type votes = map[string]map[core.NodeID]bool

func newVotes() votes { return votes{} }

var (
	stateSendReceived = core.NewKey[bool]("bracha_sendReceived")       // received SEND from broadcaster
	stateEchoSent     = core.NewKey[bool]("bracha_echoSent")           // sent ECHO
	stateReadySent    = core.NewKey[bool]("bracha_readySent")          // sent READY
	stateDelivered    = core.NewKey[bool]("bracha_delivered")          // delivered the value
	stateValue        = core.NewKey[any]("bracha_value")               // the delivered value
	stateEchoCount    = core.NewKeyWith("bracha_echoCount", newVotes)  // echo counts per value
	stateReadyCount   = core.NewKeyWith("bracha_readyCount", newVotes) // ready counts per value
	stateF            = core.NewKey[int]("bracha_f")                   // max Byzantine faults
	stateN            = core.NewKey[int]("bracha_n")                   // total number of nodes
)

// ── Algorithm ────────────────────────────────────────────────────────────────

// Algorithm implements Bracha's Reliable Broadcast.
type Algorithm struct {
	// Broadcaster is the node that initiates the broadcast.
	Broadcaster core.NodeID

	// Value is the value to broadcast.
	Value any

	// F is the maximum number of Byzantine faults tolerated.
	// The algorithm requires n > 3*F to guarantee correctness.
	F int
}

func (a *Algorithm) OnStart(n *core.Node) {
	allNodes := append([]core.NodeID{n.ID()}, n.Neighbors()...)
	nTotal := len(allNodes)

	stateSendReceived.Set(n, false)
	stateEchoSent.Set(n, false)
	stateReadySent.Set(n, false)
	stateDelivered.Set(n, false)
	stateF.Set(n, a.F)
	stateN.Set(n, nTotal)

	// Broadcaster sends SEND to all neighbors and immediately echoes
	// (as if it received its own SEND).
	if n.ID() == a.Broadcaster {
		stateSendReceived.Set(n, true)
		stateEchoSent.Set(n, true)
		for _, nb := range n.Neighbors() {
			n.Send(nb, Msg{Kind: kindSend, Value: a.Value})
			n.Send(nb, Msg{Kind: kindEcho, Value: a.Value})
		}
		// Count own echo.
		vKey := valueKey(a.Value)
		echoCount := stateEchoCount.Get(n)
		if echoCount[vKey] == nil {
			echoCount[vKey] = make(map[core.NodeID]bool)
		}
		echoCount[vKey][n.ID()] = true
	}
}

func (a *Algorithm) OnMessage(n *core.Node, msg core.Message) {
	payload, ok := msg.Payload.(Msg)
	if !ok {
		return
	}

	switch payload.Kind {
	case kindSend:
		a.handleSend(n, msg.From, payload.Value)
	case kindEcho:
		a.handleEcho(n, msg.From, payload.Value)
	case kindReady:
		a.handleReady(n, msg.From, payload.Value)
	}
}

func (a *Algorithm) OnTick(n *core.Node) {
	// No timers used.
}

// ── Phase handlers ───────────────────────────────────────────────────────────

func (a *Algorithm) handleSend(n *core.Node, from core.NodeID, value any) {
	// Only accept SEND from the designated broadcaster.
	if from != a.Broadcaster {
		return
	}

	if stateSendReceived.Get(n) {
		return // already processed SEND
	}

	stateSendReceived.Set(n, true)

	// Send ECHO to all neighbors and count own echo.
	if !stateEchoSent.Get(n) {
		stateEchoSent.Set(n, true)
		n.Broadcast(Msg{Kind: kindEcho, Value: value})
		// Count own echo.
		vKey := valueKey(value)
		echoCount := stateEchoCount.Get(n)
		if echoCount[vKey] == nil {
			echoCount[vKey] = make(map[core.NodeID]bool)
		}
		echoCount[vKey][n.ID()] = true
		a.checkThresholds(n, value)
	}
}

func (a *Algorithm) handleEcho(n *core.Node, from core.NodeID, value any) {
	vKey := valueKey(value)
	echoCount := stateEchoCount.Get(n)

	if echoCount[vKey] == nil {
		echoCount[vKey] = make(map[core.NodeID]bool)
	}
	echoCount[vKey][from] = true

	a.checkThresholds(n, value)
}

func (a *Algorithm) handleReady(n *core.Node, from core.NodeID, value any) {
	vKey := valueKey(value)
	readyCount := stateReadyCount.Get(n)

	if readyCount[vKey] == nil {
		readyCount[vKey] = make(map[core.NodeID]bool)
	}
	readyCount[vKey][from] = true

	a.checkThresholds(n, value)
}

// checkThresholds checks if ECHO or READY quorum thresholds are met
// and triggers the appropriate transitions.
func (a *Algorithm) checkThresholds(n *core.Node, value any) {
	vKey := valueKey(value)
	f := stateF.Get(n)
	nTotal := stateN.Get(n)

	echoCount := stateEchoCount.Get(n)
	readyCount := stateReadyCount.Get(n)

	echos := len(echoCount[vKey])
	readies := len(readyCount[vKey])

	// Threshold for ECHO → READY: more than (n + f) / 2
	echoThreshold := (nTotal + f) / 2

	// If we have enough ECHOs and haven't sent READY yet, send READY.
	if !stateReadySent.Get(n) && echos > echoThreshold {
		stateReadySent.Set(n, true)
		n.Broadcast(Msg{Kind: kindReady, Value: value})
		// Count own READY.
		if readyCount[vKey] == nil {
			readyCount[vKey] = make(map[core.NodeID]bool)
		}
		readyCount[vKey][n.ID()] = true
		readies = len(readyCount[vKey])
	}

	// If we received f+1 READYs and haven't sent READY yet, amplify.
	if !stateReadySent.Get(n) && readies >= f+1 {
		stateReadySent.Set(n, true)
		n.Broadcast(Msg{Kind: kindReady, Value: value})
		// Count own READY.
		if readyCount[vKey] == nil {
			readyCount[vKey] = make(map[core.NodeID]bool)
		}
		readyCount[vKey][n.ID()] = true
		readies = len(readyCount[vKey])
	}

	// If we have 2f+1 READYs, deliver.
	if !stateDelivered.Get(n) && readies >= 2*f+1 {
		stateDelivered.Set(n, true)
		stateValue.Set(n, value)
		outputs.Deliver.Emit(n, value)
	}
}

// ── Helpers ──────────────────────────────────────────────────────────────────

// valueKey converts a value to a string key for map indexing.
func valueKey(v any) string {
	return fmt.Sprintf("%v", v)
}

// ── Verification helpers ─────────────────────────────────────────────────────

// Delivered returns true if the node delivered a value.
func Delivered(sim *core.Simulator, id core.NodeID) bool {
	return stateDelivered.Get(sim.Inspect(id))
}

// DeliveredValue returns the value delivered by the node, if any.
func DeliveredValue(sim *core.Simulator, id core.NodeID) (any, bool) {
	view := sim.Inspect(id)
	return stateValue.Get(view), stateValue.Has(view)
}

// CountCorrectDeliveries returns how many non-crashed, non-Byzantine nodes
// delivered the correct value.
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

// AllCorrectDelivered returns true if all non-crashed, non-Byzantine nodes
// delivered the correct value.
func AllCorrectDelivered(sim *core.Simulator, ids []core.NodeID, expectedValue any) bool {
	d, t := CountCorrectDeliveries(sim, ids, expectedValue)
	return t > 0 && d == t
}
