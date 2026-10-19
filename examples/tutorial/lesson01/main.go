// Lesson 1 of the tutorial (docs/tutorial/01-first-algorithm.md): naive
// flooding, run once on a ring of six nodes.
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
	if !ok || received.Get(n) {
		return // not ours, or already received: ignore it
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

func main() {
	nodes := core.Numbered("N", 6) // N0 ... N5
	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.Ring(nodes),
		Algorithm: &Flood{Initiator: nodes.ID("N0"), Value: "hello"},
		Delay:     &core.SeededDelay{Min: 1, Max: 5}, // every message takes 1 to 5 time units
		Seed:      1,
		LogOutput: io.Discard, // no trace for now (lesson 2)
	})
	steps := sim.Run()

	fmt.Println("delivered:", core.ByName(sim, outputs.Deliver.Last(sim)))
	for _, id := range nodes.All() {
		for _, e := range sim.Emissions(id) {
			fmt.Printf("  %s delivered %v at t=%d\n", sim.Name(e.Node), e.Value, e.Time)
		}
	}
	fmt.Println("events:", steps, "- ended at t =", sim.Time())
}
