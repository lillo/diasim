// Lesson 7 of the tutorial (docs/tutorial/07-never-stopping.md): the
// flooding of lesson 6 with a node that crashes permanently, and the two ways
// to bound a run: the horizon and a stop condition.
package main

import (
	"fmt"
	"io"
	"os"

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

// everyNodeDelivered is a stop condition: it holds when every node has
// delivered.
func everyNodeDelivered(sim *core.Simulator) bool {
	return len(missing(sim)) == 0
}

// everyLiveNodeDelivered holds when every node that is up now has
// delivered. It is a trap: see the third run of main.
func everyLiveNodeDelivered(sim *core.Simulator) bool {
	for _, id := range sim.Nodes().All() {
		if !sim.IsCrashed(id) && len(outputs.Deliver.Values(sim, id)) == 0 {
			return false
		}
	}
	return true
}

// report prints how a run ended.
func report(name string, sim *core.Simulator) {
	end := sim.EndReason()
	if end == "" {
		end = "no event left"
	}
	fmt.Printf("%s: ended at t=%d (%s), %d messages, missing %v, down %v\n",
		name, sim.Time(), end, sim.Count(core.KindMsgSend), missing(sim), down(sim))
}

func main() {
	nodes := core.Numbered("N", 6)
	ring := func() core.SimConfig {
		cfg := config(nodes, topology.Ring(nodes), 1)
		cfg.LogOutput = io.Discard
		cfg.Delay = &core.FixedDelay{Min: 1, Max: 1} // every message takes 1
		return cfg
	}

	// N2 crashes permanently: its neighbours retransmit to it forever. The
	// horizon ends the run.
	cfg := ring()
	cfg.Failures = core.Schedule{{Node: nodes.ID("N2"), At: 1}}
	cfg.MaxTime = 200
	sim := core.New(cfg)
	sim.Run()
	report("horizon       ", sim)

	// The same, with a stop condition: the run ends when the job is done.
	cfg = ring()
	cfg.Failures = core.Schedule{{Node: nodes.ID("N2"), At: 1}}
	cfg.MaxTime = 200
	cfg.StopWhen = everyLiveNodeDelivered
	sim = core.New(cfg)
	sim.Run()
	report("stop condition", sim)

	// The trap: N2 is down only until t=30, but the run stops before it
	// recovers.
	cfg = ring()
	cfg.Failures = core.Schedule{{Node: nodes.ID("N2"), At: 1, Until: 30}}
	cfg.MaxTime = 200
	cfg.StopWhen = everyLiveNodeDelivered
	sim = core.New(cfg)
	sim.Run()
	report("trap          ", sim)

	// The right condition for a crash that ends: every node delivered.
	cfg.StopWhen = everyNodeDelivered
	sim = core.New(cfg)
	sim.Run()
	report("every node    ", sim)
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
