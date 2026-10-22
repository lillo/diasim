// Lesson 2 of the tutorial (docs/tutorial/02-reading-a-trace.md): the
// flooding of lesson 1, with its trace printed and saved.
package main

import (
	"fmt"
	"os"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
	"github.com/lillo/diasim/pkg/trace"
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

func main() {
	// The trace also goes to a file, to read it again with cmd/trace.
	if err := os.MkdirAll("results", 0o755); err != nil {
		panic(err)
	}
	f, err := os.Create("results/lesson02.jsonl")
	if err != nil {
		panic(err)
	}
	jsonl := trace.NewJSONWriter(f)

	nodes := core.Numbered("N", 6)
	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.Ring(nodes),
		Algorithm: &Flood{Initiator: nodes.ID("N0"), Value: "hello"},
		Delay:     &core.SeededDelay{Min: 1, Max: 5},
		Seed:      1,
		LogOutput: os.Stdout,      // the trace as text, in the terminal
		LogLevel:  core.LevelInfo, // without the DEBUG records (sends, timers)
		Trace:     []core.Sink{jsonl},
	})
	steps := sim.Run()
	if err := jsonl.Close(); err != nil { // writes what is left and closes the file
		panic(err)
	}
	fmt.Println("events:", steps, "- ended at t =", sim.Time())
}
