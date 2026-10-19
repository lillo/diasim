package main

import (
	"fmt"
	"testing"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

// network is a topology the tests run on, with its name.
type network struct {
	name  string
	build func(nodes core.Nodes) *topology.Graph
}

// networks are the topologies of the tests: all connected. A slice, not a
// map, so that the tests always run in the same order.
var networks = []network{
	{"ring", topology.Ring},
	{"line", topology.Line},
	{"mesh", topology.FullMesh},
}

// The specification of flooding on a reliable connected network: every node
// delivers the initiator's value (validity), and only once (no
// duplication). Checked on the outputs, for many delays (seeds), sizes and
// topologies.
func TestEveryNodeDeliversOnce(t *testing.T) {
	for _, net := range networks {
		for _, size := range []int{2, 5, 12} {
			for seed := int64(1); seed <= 50; seed++ {
				nodes := core.Numbered("N", size)
				sim := core.New(config(nodes, net.build(nodes), seed))
				sim.Run()
				for _, id := range nodes.All() {
					got := outputs.Deliver.Values(sim, id)
					if len(got) != 1 || got[0] != "hello" {
						t.Fatalf("%s, %d nodes, seed %d: %s delivered %v", net.name, size, seed, sim.Name(id), got)
					}
				}
				if v := sim.Violations(); len(v) > 0 {
					t.Fatalf("%s, %d nodes, seed %d: %v", net.name, size, seed, v)
				}
			}
		}
	}
}

// The oracle reads the state, the test above the outputs: they agree.
func TestOracleAgreesWithOutputs(t *testing.T) {
	nodes := core.Numbered("N", 6)
	sim := core.New(config(nodes, topology.Ring(nodes), 7))
	sim.Run()
	for _, id := range nodes.All() {
		if Received(sim, id) != (len(outputs.Deliver.Values(sim, id)) == 1) {
			t.Errorf("%s: oracle %v, outputs %v", sim.Name(id), Received(sim, id), outputs.Deliver.Values(sim, id))
		}
	}
}

// Each node sends the value once to each neighbour but the one it got it
// from: one message per directed link, minus one for each node but the
// initiator.
func TestMessagesPerLink(t *testing.T) {
	for _, net := range networks {
		nodes := core.Numbered("N", 12)
		topo := net.build(nodes)
		links := 0
		for _, id := range nodes.All() {
			links += topo.Degree(id)
		}
		sim := core.New(config(nodes, topo, 3))
		sim.Run()
		sent := sim.Count(core.KindMsgSend)
		if want := links - (nodes.Len() - 1); sent != want {
			t.Errorf("%s: %d messages, want %d (%d directed links)", net.name, sent, want, links)
		}
	}
}

// Same seed, same execution: the traces are identical record by record.
func TestDeterminism(t *testing.T) {
	nodes := core.Numbered("N", 8)
	trace := func(seed int64) string {
		sim := core.New(config(nodes, topology.Ring(nodes), seed))
		sim.Run()
		return fmt.Sprint(sim.Logger().Records())
	}
	if trace(5) != trace(5) {
		t.Error("two runs with seed 5 differ")
	}
	if trace(5) == trace(6) {
		t.Error("seeds 5 and 6 give the same execution: the delays should differ")
	}
}

// slowLink is a delay model: every message takes 1 time unit, except on the
// link from From to To, where it takes Slow.
type slowLink struct {
	From, To core.NodeID
	Slow     int64
}

// Delay is the only method of a delay model: how long the message from
// `from` to `to` travels.
func (d slowLink) Delay(from, to core.NodeID, _ any) int64 {
	if from == d.From && to == d.To {
		return d.Slow
	}
	return 1
}

// A targeted scenario: on a ring, the link N0→N1 is very slow, so the value
// reaches N1 the long way round (through N5, N4, N3, N2) long before the
// direct message. Random delays between 1 and 5 never produce this order.
// Every node must still deliver once, and N1 at time 5.
func TestSlowLink(t *testing.T) {
	nodes := core.Numbered("N", 6)
	cfg := config(nodes, topology.Ring(nodes), 1)
	cfg.Delay = slowLink{From: nodes.ID("N0"), To: nodes.ID("N1"), Slow: 50}
	sim := core.New(cfg)
	sim.Run()
	for _, id := range nodes.All() {
		if got := outputs.Deliver.Values(sim, id); len(got) != 1 || got[0] != "hello" {
			t.Fatalf("%s delivered %v", sim.Name(id), got)
		}
	}
	if e := sim.Emissions(nodes.ID("N1")); e[0].Time != 5 {
		t.Errorf("N1 delivered at t=%d, want 5 (the long way round)", e[0].Time)
	}
}
