// Lesson 9 of the tutorial (docs/tutorial/09-bracha.md): Bracha's reliable
// broadcast, which tolerates F Byzantine nodes out of n > 3F, against the
// attacks of lesson 8.
package main

import (
	"fmt"
	"io"
	"math/rand"

	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

// The three messages of the algorithm. Each carries the value it is about.
type (
	Send  struct{ Value string } // the initiator's broadcast
	Echo  struct{ Value string } // "the initiator sent me this value"
	Ready struct{ Value string } // "enough nodes vouch for this value"
)

func (m Send) String() string  { return fmt.Sprintf("SEND(%s)", m.Value) }
func (m Echo) String() string  { return fmt.Sprintf("ECHO(%s)", m.Value) }
func (m Ready) String() string { return fmt.Sprintf("READY(%s)", m.Value) }

// votes are, for each value, the nodes that sent it.
type votes = map[string]map[core.NodeID]bool

func newVotes() votes { return votes{} }

var (
	// On stable storage: what the node has done, never to be done twice.
	echoed    = core.NewStableVar[bool]("echoed")
	readySent = core.NewStableVar[bool]("readySent")
	delivered = core.NewStableVar[bool]("delivered")

	// Volatile: the votes received.
	echoes  = core.NewVarWith("echoes", newVotes)
	readies = core.NewVarWith("readies", newVotes)
)

// Bracha is Bracha's reliable broadcast, on a full mesh.
type Bracha struct {
	Initiator core.NodeID // the node that broadcasts
	Value     string      // what it broadcasts
	F         int         // how many Byzantine nodes it tolerates: n > 3F
}

// OnStart runs when a node starts. The initiator sends its value to every
// node, and echoes it itself.
func (a *Bracha) OnStart(n *core.Node) {
	if size := len(n.Neighbors()) + 1; size <= 3*a.F {
		panic(fmt.Sprintf("bracha: %d nodes cannot tolerate F = %d: n > 3F is required", size, a.F))
	}
	if n.ID() == a.Initiator && !echoed.Get(n) {
		n.Broadcast(Send{Value: a.Value})
		a.echo(n, a.Value)
	}
}

// OnMessage runs when a message is delivered to a node.
func (a *Bracha) OnMessage(n *core.Node, m core.Message) {
	switch msg := m.Payload.(type) {
	case Send:
		if m.From == a.Initiator && !echoed.Get(n) { // only the initiator's, only the first
			a.echo(n, msg.Value)
		}
	case Echo:
		vote(echoes.Get(n), msg.Value, m.From)
		a.check(n, msg.Value)
	case Ready:
		vote(readies.Get(n), msg.Value, m.From)
		a.check(n, msg.Value)
	}
}

// OnTick runs when a timer fires: Bracha has no timers.
func (a *Bracha) OnTick(n *core.Node) {}

// echo sends ECHO(v) to every node, once, and counts the node's own echo.
func (a *Bracha) echo(n *core.Node, v string) {
	echoed.Set(n, true)
	n.Broadcast(Echo{Value: v})
	vote(echoes.Get(n), v, n.ID())
	a.check(n, v)
}

// check applies the READY and the DELIVER rules to value v.
func (a *Bracha) check(n *core.Node, v string) {
	size := len(n.Neighbors()) + 1
	if !readySent.Get(n) && (2*len(echoes.Get(n)[v]) > size+a.F || len(readies.Get(n)[v]) >= a.F+1) {
		readySent.Set(n, true)
		n.Broadcast(Ready{Value: v})
		vote(readies.Get(n), v, n.ID())
	}
	if !delivered.Get(n) && len(readies.Get(n)[v]) >= 2*a.F+1 {
		delivered.Set(n, true)
		outputs.Deliver.Emit(n, v)
	}
}

// vote records that node from sent value v.
func vote(vs votes, v string, from core.NodeID) {
	if vs[v] == nil {
		vs[v] = map[core.NodeID]bool{}
	}
	vs[v][from] = true
}

// config is a run of Bracha on a full mesh of the given nodes, with F = f.
func config(ids []core.NodeID, f int, seed int64) core.SimConfig {
	return core.SimConfig{
		Nodes:     ids,
		Topology:  topology.FullMesh(ids),
		Algorithm: &Bracha{Initiator: ids[0], Value: "hello", F: f},
		Delay:     &core.SeededDelay{Min: 1, Max: 5},
		Seed:      seed,
		LogOutput: io.Discard,
	}
}

// liar rewrites the messages of a Byzantine node: every value it sends
// becomes Value.
type liar struct{ Value string }

func (l liar) InterceptSend(_ core.NodeID, a core.Action, _ []core.NodeID, _ *rand.Rand) []core.Action {
	return []core.Action{a.WithPayload(lie(a.Payload, l.Value))}
}

// lie returns the message p with the value v in place of its own.
func lie(p any, v string) any {
	switch p.(type) {
	case Send:
		return Send{Value: v}
	case Echo:
		return Echo{Value: v}
	case Ready:
		return Ready{Value: v}
	}
	return p
}

// splitBrain is a coalition that tells half of the correct nodes "hello"
// and the other half "evil" (adversary.SplitBrain chooses the halves).
func splitBrain() core.Adversary {
	return &adversary.SplitBrain{Lie: func(p any, group int) any {
		return lie(p, []string{"hello", "evil"}[group])
	}}
}

// outcome returns the values the correct nodes delivered, and how many of
// them delivered each.
func outcome(sim *core.Simulator, ids []core.NodeID) map[string]int {
	out := map[string]int{}
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		if got := outputs.Deliver.Values(sim, id); len(got) > 0 {
			out[got[0].(string)]++
		} else {
			out["(nothing)"]++
		}
	}
	return out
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

func main() {
	ids := core.IDs("N", 7) // n = 7 tolerates F = 2

	// No faults.
	sim := core.New(config(ids, 2, 1))
	sim.Run()
	fmt.Println("no faults:            ", outcome(sim, ids), sends(sim), "messages")

	// Two liars, N5 and N6, as the relay of lesson 8.
	cfg := config(ids, 2, 1)
	cfg.Byzantine = &core.ByzantineConfig{
		FixedByzantineNodes: []core.NodeID{"N5", "N6"},
		Adversary:           adversary.Intercept(liar{Value: "evil"}),
	}
	sim = core.New(cfg)
	sim.Run()
	fmt.Println("two liars:            ", outcome(sim, ids))

	// A coalition that splits the correct nodes in two, with and without
	// the initiator, at most F = 2 nodes and then F+1 = 3, on 100 seeds.
	for _, coalition := range [][]core.NodeID{
		{"N5", "N6"},
		{"N0", "N6"},
		{"N0", "N5", "N6"},
	} {
		split, none := 0, 0
		for seed := int64(1); seed <= 100; seed++ {
			cfg := config(ids, 2, seed)
			cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: coalition, Adversary: splitBrain()}
			sim := core.New(cfg)
			sim.Run()
			o := outcome(sim, ids)
			switch {
			case o["hello"] > 0 && o["evil"] > 0:
				split++
			case o["(nothing)"] > 0:
				none++
			}
		}
		fmt.Printf("coalition %-12s: %3d runs out of 100 with correct nodes disagreeing, %3d with some delivering nothing\n",
			fmt.Sprint(coalition), split, none)
	}
}
