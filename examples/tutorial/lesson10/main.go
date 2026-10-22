// Lesson 10 of the tutorial (docs/tutorial/10-replaying-a-run.md): a run of
// the flooding of lesson 5 that goes wrong, saved, reopened and replayed.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
	"github.com/lillo/diasim/pkg/trace"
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
	// received: the node has the value; value: which one, to retransmit it.
	received = core.NewVar[bool]("received")
	// The same two, on stable storage (with Flood.Remember and KeepValue).
	keptReceived = core.NewStableVar[bool]("keptReceived")
	keptValue    = core.NewStableVar[any]("keptValue")
	value        = core.NewVar[any]("value")
	// pending: the neighbours that have not acknowledged the value yet.
	pending = core.NewVarWith("pending", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
)

// retry fires every RetryInterval while some neighbour has not acknowledged.
var retry = core.NewTimer("retry")

// Flood is flooding with acknowledgements.
type Flood struct {
	Initiator core.NodeID // the node that broadcasts
	Value     any         // what it broadcasts
	Remember  bool        // keep received on stable storage, and resend after a restart
	KeepValue bool        // keep value on stable storage too (the fix of lesson 6)
}

// has reports whether the node has the value.
func (a *Flood) has(n *core.Node) bool {
	if a.Remember {
		return keptReceived.Get(n)
	}
	return received.Get(n)
}

// valueOf returns the value the node has.
func (a *Flood) valueOf(n *core.Node) any {
	if a.KeepValue {
		return keptValue.Get(n)
	}
	return value.Get(n)
}

// OnStart runs when a node starts, and again when it recovers from a crash.
// With Remember, it is the OnStart of lesson 6.
func (a *Flood) OnStart(n *core.Node) {
	if !a.Remember {
		if n.ID() == a.Initiator {
			a.deliver(n, a.Value)
			a.forward(n, core.NoNode)
		}
		return
	}
	if n.ID() == a.Initiator && !a.has(n) {
		a.deliver(n, a.Value)
	}
	if a.has(n) {
		a.forward(n, core.NoNode)
	}
}

// OnMessage runs when a message is delivered to a node.
func (a *Flood) OnMessage(n *core.Node, m core.Message) {
	switch msg := m.Payload.(type) {
	case Msg:
		n.Send(m.From, Ack{}) // every copy, also a duplicate: its ACK may have been lost
		if a.has(n) {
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
	for nb := range n.Neighbors() {
		if pending.Get(n)[nb] {
			n.Send(nb, Msg{Value: a.valueOf(n)})
		}
	}
}

// deliver records that the node has the value, and outputs it.
func (a *Flood) deliver(n *core.Node, v any) {
	received.Set(n, true)
	keptReceived.Set(n, true)
	value.Set(n, v)
	keptValue.Set(n, v)
	outputs.Deliver.Emit(n, v)
}

// forward sends the value to every neighbour but except, and waits for
// their acknowledgements.
func (a *Flood) forward(n *core.Node, except core.NodeID) {
	for nb := range n.Neighbors() {
		if nb != except {
			n.Send(nb, Msg{Value: a.valueOf(n)})
			pending.Get(n)[nb] = true
		}
	}
	if len(pending.Get(n)) > 0 {
		retry.Every(n, RetryInterval)
	}
}

// config is the simulation of lesson 5 with crashes at random and losses.
func config(nodes core.Nodes, seed int64) core.SimConfig {
	return core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.Ring(nodes),
		Algorithm: &Flood{Initiator: nodes.ID("N0"), Value: "hello"},
		Delay:     &core.SeededDelay{Min: 1, Max: 5},
		Seed:      seed,
		LogOutput: io.Discard,
		Failures: &core.FailureConfig{
			NodeFailureRate:    0.25,
			FirstFailureAfter:  1,
			FailureDurationMin: 5,
			FailureDurationMax: 20,
		},
	}
}

// firstFailing returns the first seed, up to 1000, whose run has a
// violation.
func firstFailing(nodes core.Nodes) int64 {
	for seed := int64(1); seed <= 1000; seed++ {
		sim := core.New(config(nodes, seed))
		sim.Run()
		if len(sim.Violations()) > 0 {
			return seed
		}
	}
	panic("no run with a violation in the first 1000 seeds")
}

// replay runs the configuration with the decisions of a saved trace.
func replay(cfg core.SimConfig, path string) *core.Simulator {
	recs, err := trace.ReadJSONFile(path)
	if err != nil {
		panic(err)
	}
	decisions, err := core.DecisionsFrom(recs)
	if err != nil {
		panic(err)
	}
	cfg.Replay = decisions
	sim := core.New(cfg)
	sim.Run()
	return sim
}

func main() {
	nodes := core.Numbered("N", 8)

	// 1. Find a run that goes wrong, and save its trace.
	seed := firstFailing(nodes)
	if err := os.MkdirAll("results", 0o755); err != nil {
		panic(err)
	}
	f, err := os.Create("results/lesson10.jsonl")
	if err != nil {
		panic(err)
	}
	jsonl := trace.NewJSONWriter(f)
	cfg := config(nodes, seed)
	cfg.Trace = []core.Sink{jsonl}
	sim := core.New(cfg)
	sim.Run()
	if err := jsonl.Close(); err != nil {
		panic(err)
	}
	fmt.Printf("seed %d: %s\n", seed, nodes.Sprint(sim.Violations()))

	// 2. Replay it: the same run, whatever the seed and the failure model.
	cfg = config(nodes, 999)
	cfg.Failures = nil
	again := replay(cfg, "results/lesson10.jsonl")
	fmt.Printf("replay: %s, divergence %q\n", nodes.Sprint(again.Violations()), again.Divergence())

	// 3. Replay it with a first fix: received on stable storage.
	cfg = config(nodes, seed)
	cfg.Algorithm = &Flood{Initiator: nodes.ID("N0"), Value: "hello", Remember: true}
	fixed := replay(cfg, "results/lesson10.jsonl")
	fmt.Printf("first fix: ended %q at t=%d\n  %s\n", fixed.EndReason(), fixed.Time(), fixed.Divergence())

	// 4. Replay it with the fix of lesson 6: value on stable storage too.
	cfg.Algorithm = &Flood{Initiator: nodes.ID("N0"), Value: "hello", Remember: true, KeepValue: true}
	fixed = replay(cfg, "results/lesson10.jsonl")
	fmt.Printf("second fix: ended %q at t=%d\n  %s\n", fixed.EndReason(), fixed.Time(), fixed.Divergence())

	// 5. The second fix on the run of the same seed, without replay.
	sim = core.New(cfg)
	sim.Run()
	fmt.Printf("second fix, seed %d: %s\n", seed, nodes.Sprint(sim.Violations()))
}
