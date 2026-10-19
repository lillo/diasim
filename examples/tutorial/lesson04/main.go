// Lesson 4 of the tutorial (docs/tutorial/04-when-a-node-crashes.md): the
// flooding of lesson 3 on a line, where one node is down when the value goes
// by, and on networks that lose messages.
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

// Msg is the only message of the algorithm: it carries the value.
type Msg struct{ Value any }

// String is how the trace shows the message.
func (m Msg) String() string { return fmt.Sprintf("FLOOD(%v)", m.Value) }

// received is a state variable: every node has its own value of it.
var received = core.NewVar[bool]("received")

// Flood is the algorithm. Its fields are the configuration, the same for
// every node; the state of each node lives in variables like received.
type Flood struct {
	Initiator core.NodeID // the node that broadcasts
	Value     any         // what it broadcasts
}

// OnStart runs when a node starts, and again when it recovers from a crash.
func (a *Flood) OnStart(n *core.Node) {
	if n.ID() == a.Initiator {
		a.deliver(n, a.Value)
		n.Broadcast(Msg{Value: a.Value})
	}
}

// OnMessage runs when a message is delivered to a node.
func (a *Flood) OnMessage(n *core.Node, m core.Message) {
	msg, ok := m.Payload.(Msg)
	if !ok {
		return // not ours
	}
	if received.Get(n) {
		n.Note("already have it, ignoring the copy from %s", n.NameOf(m.From))
		return
	}
	a.deliver(n, msg.Value)
	n.Broadcast(msg, m.From) // to every neighbour but the sender
}

// OnTick runs when a timer fires: flooding has no timers.
func (a *Flood) OnTick(n *core.Node) {}

// deliver records that the node has the value, and outputs it.
func (a *Flood) deliver(n *core.Node, v any) {
	received.Set(n, true)
	outputs.Deliver.Emit(n, v)
}

// Received is an oracle: after a run, it reads node id's variable.
func Received(sim *core.Simulator, id core.NodeID) bool {
	return received.Get(sim.Inspect(id))
}

// config is the simulation of the previous lessons, on any topology.
func config(nodes core.Nodes, topo core.TopologyReader, seed int64) core.SimConfig {
	return core.SimConfig{
		Nodes:     nodes,
		Topology:  topo,
		Algorithm: &Flood{Initiator: nodes.ID("N0"), Value: "hello"},
		Delay:     &core.SeededDelay{Min: 1, Max: 5},
		Seed:      seed,
		LogOutput: os.Stdout,
		LogLevel:  core.LevelInfo,
	}
}

// missing returns the names of the nodes that did not deliver.
func missing(sim *core.Simulator) []string {
	var out []string
	for _, id := range sim.Nodes().All() {
		if len(outputs.Deliver.Values(sim, id)) == 0 {
			out = append(out, sim.Name(id))
		}
	}
	return out
}

// down returns the names of the nodes that are crashed at the end of the run.
func down(sim *core.Simulator) []string {
	var out []string
	for _, id := range sim.Nodes().All() {
		if sim.IsCrashed(id) {
			out = append(out, sim.Name(id))
		}
	}
	return out
}

func main() {
	// One crash at the wrong time: N2 is down from t=1 to t=10, while the
	// value goes by.
	nodes := core.Numbered("N", 6)
	cfg := config(nodes, topology.Line(nodes), 1)
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1} // every message takes 1
	cfg.Failures = core.Schedule{{Node: nodes.ID("N2"), At: 1, Until: 10}}
	sim := core.New(cfg)
	sim.Run()
	fmt.Println("missing:", missing(sim))
	fmt.Println("down at the end:", down(sim))

	// Losses: how many runs out of 100 leave some node without the value?
	fmt.Println()
	nodes = core.Numbered("N", 12)
	for _, net := range []struct {
		name  string
		build func(core.Nodes) *topology.Graph
	}{{"line", topology.Line}, {"ring", topology.Ring}, {"mesh", topology.FullMesh}} {
		failed := 0
		for seed := int64(1); seed <= 100; seed++ {
			cfg := config(nodes, net.build(nodes), seed)
			cfg.LogOutput = io.Discard
			cfg.Loss = network.Bernoulli{P: 0.1}
			sim := core.New(cfg)
			sim.Run()
			if len(missing(sim)) > 0 {
				failed++
			}
		}
		fmt.Printf("%-4s: %3d runs out of 100 leave some node without the value\n", net.name, failed)
	}

	// Failures at random: a quarter of the nodes of a ring crash, and
	// recover, at times drawn from the seed.
	fmt.Println()
	cfg = config(nodes, topology.Ring(nodes), 10)
	cfg.LogOutput = io.Discard
	cfg.Failures = &core.FailureConfig{
		NodeFailureRate:    0.25, // a quarter of the nodes crash, once
		FirstFailureAfter:  1,    // at a time between 1+1 and 1+10
		FailureDurationMin: 5,    // and stay down between 5
		FailureDurationMax: 20,   // and 20 time units
	}
	sim = core.New(cfg)
	sim.Run()
	for _, r := range sim.Logger().Records() {
		if r.Kind == core.KindNodeCrash || r.Kind == core.KindNodeRecover {
			fmt.Printf("t=%-3d %-12v %s\n", r.Time, r.Kind, sim.Name(r.Node))
		}
	}
	fmt.Println("missing:", missing(sim))
	fmt.Println("down at the end:", down(sim))
}
