// Lesson 8 of the tutorial (docs/tutorial/08-a-byzantine-node.md): the
// flooding of lesson 6 with a Byzantine node, which lies about the value.
package main

import (
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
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
		a.forward(n, core.NoNode)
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
	for nb := range n.Neighbors() {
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
	for nb := range n.Neighbors() {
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

// liar is an interceptor: it rewrites the messages a Byzantine node sends.
// It replaces the value in every Msg sent to the nodes in To (to every node,
// if To is empty) with Value, and lets every other message through.
type liar struct {
	Value any
	To    []core.NodeID
}

func (l liar) InterceptSend(_ core.NodeID, a core.Action, _ []core.NodeID, _ *core.Rand) []core.Action {
	if _, ok := a.Payload().(Msg); ok && (len(l.To) == 0 || slices.Contains(l.To, a.To())) {
		a = a.WithPayload(Msg{Value: l.Value})
	}
	return []core.Action{a}
}

// show prints what each node delivered, and which nodes are Byzantine.
func show(sim *core.Simulator) {
	for _, id := range sim.Nodes().All() {
		role := ""
		if sim.IsByzantine(id) {
			role = "  (Byzantine)"
		}
		fmt.Printf("  %-3s delivered %v%s\n", sim.Name(id), outputs.Deliver.Values(sim, id), role)
	}
}

// fooled returns the names of the correct nodes that delivered something
// other than the value.
func fooled(sim *core.Simulator, value any) []string {
	var out []string
	for _, id := range sim.Nodes().All() {
		if got := outputs.Deliver.Values(sim, id); sim.IsCorrect(id) && len(got) > 0 && got[0] != value {
			out = append(out, sim.Name(id))
		}
	}
	return out
}

func main() {
	nodes := core.Numbered("N", 6)

	// A Byzantine relay: N3, on a line, forwards a value of its own. Its
	// trace is printed.
	cfg := config(nodes, topology.Line(nodes), 1)
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1} // every message takes 1
	cfg.Byzantine = &core.ByzantineConfig{
		FixedByzantineNodes: nodes.IDs("N3"),
		Adversary:           adversary.Intercept(liar{Value: "evil"}),
	}
	sim := core.New(cfg)
	sim.Run()
	fmt.Println("a Byzantine relay:")
	show(sim)

	// A Byzantine initiator: N0, on a ring, tells N1 the value and N5
	// another one.
	cfg = config(nodes, topology.Ring(nodes), 1)
	cfg.LogOutput = io.Discard
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.Byzantine = &core.ByzantineConfig{
		FixedByzantineNodes: nodes.IDs("N0"),
		Adversary:           adversary.Intercept(liar{Value: "evil", To: nodes.IDs("N5")}),
	}
	sim = core.New(cfg)
	sim.Run()
	fmt.Println("a Byzantine initiator:")
	show(sim)

	// One liar in a full mesh of 12 nodes, with random delays.
	nodes = core.Numbered("N", 12)
	runs, victims := 0, 0
	for seed := int64(1); seed <= 100; seed++ {
		cfg := config(nodes, topology.FullMesh(nodes), seed)
		cfg.LogOutput = io.Discard
		cfg.Byzantine = &core.ByzantineConfig{
			FixedByzantineNodes: nodes.IDs("N3"),
			Adversary:           adversary.Intercept(liar{Value: "evil"}),
		}
		sim := core.New(cfg)
		sim.Run()
		if f := fooled(sim, "hello"); len(f) > 0 {
			runs++
			victims += len(f)
		}
	}
	fmt.Printf("one liar in a mesh of 12: %d runs out of 100 with correct nodes fooled, %d nodes in all\n", runs, victims)
}
