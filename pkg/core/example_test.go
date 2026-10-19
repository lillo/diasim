package core_test

import (
	"fmt"
	"io"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

// Flood is naive flooding: the initiator broadcasts a value, and every node
// forwards the first copy it receives.
type Flood struct{ Initiator core.NodeID }

var got = core.NewVar[bool]("got")

func (a *Flood) OnStart(n *core.Node) {
	if n.ID() == a.Initiator {
		got.Set(n, true)
		outputs.Deliver.Emit(n, "hello")
		n.Broadcast("hello")
	}
}

func (a *Flood) OnMessage(n *core.Node, m core.Message) {
	if !got.Get(n) {
		got.Set(n, true)
		outputs.Deliver.Emit(n, m.Payload)
		n.Broadcast(m.Payload, m.From) // to every neighbour but the sender
	}
}

func (a *Flood) OnTick(*core.Node) {}

// A first simulation: naive flooding on a ring of five nodes.
func Example() {
	nodes := core.Numbered("N", 5)
	sim := core.New(core.SimConfig{
		Nodes: nodes, Topology: topology.Ring(nodes),
		Algorithm: &Flood{Initiator: nodes.ID("N0")},
		Delay:     &core.SeededDelay{Min: 1, Max: 5},
		Seed:      42,
		LogOutput: io.Discard, // no text trace
	})
	steps := sim.Run()
	fmt.Println(core.ByName(sim, outputs.Deliver.Last(sim)))
	fmt.Println(steps, "events, ended at t =", sim.Time())
	// Output:
	// map[N0:hello N1:hello N2:hello N3:hello N4:hello]
	// 11 events, ended at t = 12
}
