// Lesson 3 of the tutorial (docs/tutorial/03-testing-an-algorithm.md):
// the flooding of lesson 2, with an oracle and the tests of its
// specification (main_test.go).
package main

import (
	"fmt"
	"io"

	"github.com/lillo/diasim/pkg/core"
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

// OnStart runs when a node starts.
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
		LogOutput: io.Discard, // no trace: hundreds of runs
	}
}

func main() {
	nodes := core.Numbered("N", 6)
	sim := core.New(config(nodes, topology.Ring(nodes), 1))
	steps := sim.Run()
	fmt.Println("delivered:", core.ByName(sim, outputs.Deliver.Last(sim)))
	fmt.Println("events:", steps, "- ended at t =", sim.Time())
}
