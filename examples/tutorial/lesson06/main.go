// Lesson 6 of the tutorial (docs/tutorial/06-delivering-twice.md): the
// flooding of lesson 5 with what a node delivered on stable storage, so that
// a crash does not erase it.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/network"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

// Msg carries the value, as in the previous lessons.
type Msg struct{ Value any }

// Ack acknowledges a Msg: the neighbour has the value.
type Ack struct{}

// String is how the trace shows the messages.
func (m Msg) String() string { return fmt.Sprintf("FLOOD(%v)", m.Value) }
func (Ack) String() string   { return "ACK" }

// RetryInterval is the period of the retransmissions: longer than the
// longest round trip (two messages of at most 5), so that without failures
// an acknowledgement always arrives before the retransmission.
const RetryInterval = 11

var (
	// On stable storage, they survive a crash: received, the node has
	// delivered; value, what it delivered.
	received = core.NewStableVar[bool]("received")
	value    = core.NewStableVar[any]("value")
	// pending: the neighbours that have not acknowledged the value yet.
	pending = core.NewVarWith("pending", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
)

// retry fires every RetryInterval while some neighbour has not acknowledged.
var retry = core.NewTimer("retry")

// Flood is flooding with acknowledgements.
type Flood struct {
	Initiator core.NodeID // the node that broadcasts
	Value     any         // what it broadcasts
}

// OnStart runs when a node starts, and again when it recovers from a crash.
// The initiator delivers, unless it did before a crash; a node that has the
// value, at the start or after a restart, sends it to every neighbour: after
// a crash it no longer knows which of them acknowledged it.
func (a *Flood) OnStart(n *core.Node) {
	if n.ID() == a.Initiator && !received.Get(n) {
		a.deliver(n, a.Value)
	}
	if received.Get(n) {
		a.forward(n, "")
	}
}

// OnMessage runs when a message is delivered to a node.
func (a *Flood) OnMessage(n *core.Node, m core.Message) {
	switch msg := m.Payload.(type) {
	case Msg:
		n.Send(m.From, Ack{}) // every copy, also a duplicate: its ACK may have been lost
		if received.Get(n) {
			return
		}
		a.deliver(n, msg.Value)
		a.forward(n, m.From)
	case Ack:
		delete(pending.Get(n), m.From)
		if len(pending.Get(n)) == 0 {
			retry.Stop(n) // everybody has it: no more retransmissions
		}
	}
}

// OnTick runs when a timer fires: retransmit to the neighbours that have
// not acknowledged.
func (a *Flood) OnTick(n *core.Node) {
	if !retry.Fired(n) {
		return
	}
	// In neighbour order, not by ranging over the map: Go visits a map in a
	// random order, and the run would not be reproducible (lesson 3).
	for _, nb := range n.Neighbors() {
		if pending.Get(n)[nb] {
			n.Send(nb, Msg{Value: value.Get(n)})
		}
	}
}

// deliver records that the node has the value, and outputs it.
func (a *Flood) deliver(n *core.Node, v any) {
	received.Set(n, true)
	value.Set(n, v)
	outputs.Deliver.Emit(n, v)
}

// forward sends the value to every neighbour but except, and waits for
// their acknowledgements.
func (a *Flood) forward(n *core.Node, except core.NodeID) {
	for _, nb := range n.Neighbors() {
		if nb != except {
			n.Send(nb, Msg{Value: value.Get(n)})
			pending.Get(n)[nb] = true
		}
	}
	if len(pending.Get(n)) > 0 {
		retry.Every(n, RetryInterval)
	}
}

// config is the simulation of the previous lessons, on any topology.
func config(ids []core.NodeID, topo core.TopologyReader, seed int64) core.SimConfig {
	return core.SimConfig{
		Nodes:     ids,
		Topology:  topo,
		Algorithm: &Flood{Initiator: ids[0], Value: "hello"},
		Delay:     &core.SeededDelay{Min: 1, Max: 5},
		Seed:      seed,
		LogOutput: os.Stdout,
		LogLevel:  core.LevelInfo,
	}
}

// missing returns the nodes that did not deliver.
func missing(sim *core.Simulator, ids []core.NodeID) []core.NodeID {
	var out []core.NodeID
	for _, id := range ids {
		if len(outputs.Deliver.Values(sim, id)) == 0 {
			out = append(out, id)
		}
	}
	return out
}

func main() {
	// The initiator crashes at t=1 and recovers at t=3.
	ids := core.IDs("N", 6)
	cfg := config(ids, topology.Line(ids), 1)
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1} // every message takes 1
	cfg.Failures = core.Schedule{{Node: "N0", At: 1, Until: 3}}
	sim := core.New(cfg)
	sim.Run()
	fmt.Println("missing:", missing(sim, ids))
	fmt.Println("violations:", sim.Violations())

	// N3 is down when the value arrives, and N2 crashes before
	// retransmitting it: the counterexample of lesson 5. Its trace is
	// printed too.
	fmt.Println()
	cfg = config(ids, topology.Line(ids), 1)
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.Failures = core.Schedule{
		{Node: "N3", At: 2, Until: 20},
		{Node: "N2", At: 5, Until: 6},
	}
	sim = core.New(cfg)
	sim.Run()
	fmt.Println("missing:", missing(sim, ids))
	fmt.Println("violations:", sim.Violations())

	// Crashes at random and losses, on 100 seeds.
	fmt.Println()
	ids = core.IDs("N", 12)
	for _, net := range []struct {
		name  string
		build func([]core.NodeID) *topology.Graph
	}{{"line", topology.Line}, {"ring", topology.Ring}, {"mesh", topology.FullMesh}} {
		failed := 0
		for seed := int64(1); seed <= 100; seed++ {
			sim := core.New(withFailures(config(ids, net.build(ids), seed)))
			sim.Run()
			if len(missing(sim, ids)) > 0 || len(sim.Violations()) > 0 {
				failed++
			}
		}
		fmt.Printf("%-4s: %3d runs out of 100 break validity or no duplication\n", net.name, failed)
	}
}

// withFailures adds crashes at random and losses to a configuration: a
// quarter of the nodes crash once, and recover; 10% of the messages are
// lost.
func withFailures(cfg core.SimConfig) core.SimConfig {
	cfg.LogOutput = io.Discard
	cfg.Failures = &core.FailureConfig{
		NodeFailureRate:    0.25,
		FirstFailureAfter:  1,
		FailureDurationMin: 5,
		FailureDurationMax: 20,
	}
	cfg.Loss = network.Bernoulli{P: 0.1}
	return cfg
}

// sends counts the messages sent in a run.
func sends(sim *core.Simulator) int {
	sent := 0
	for _, r := range sim.Logger().Records() {
		if r.Kind == core.KindMsgSend {
			sent++
		}
	}
	return sent
}
