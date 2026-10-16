package main

import (
	"io"
	"slices"
	"testing"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/network"
	"github.com/lillo/diasim/pkg/topology"
)

type namedTopology struct {
	name  string
	build func([]core.NodeID) *topology.Graph
}

var networks = []namedTopology{
	{"ring", topology.Ring},
	{"line", topology.Line},
	{"mesh", topology.FullMesh},
}

// The counterexample of lesson 4 is one no more: N2 gets the value from
// N1's retransmission, and passes it on.
func TestCrashAtTheWrongTime(t *testing.T) {
	ids := core.IDs("N", 6)
	cfg := config(ids, topology.Line(ids), 1)
	cfg.LogOutput = io.Discard
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.Failures = core.Schedule{{Node: "N2", At: 1, Until: 10}}
	sim := core.New(cfg)
	sim.Run()
	if got := missing(sim, ids); len(got) > 0 {
		t.Errorf("missing %v, want none", got)
	}
}

// With 10% of the messages lost, every node delivers, once.
func TestLosses(t *testing.T) {
	for _, net := range networks {
		ids := core.IDs("N", 12)
		for seed := int64(1); seed <= 100; seed++ {
			cfg := config(ids, net.build(ids), seed)
			cfg.LogOutput = io.Discard
			cfg.Loss = network.Bernoulli{P: 0.1}
			sim := core.New(cfg)
			sim.Run()
			if got := missing(sim, ids); len(got) > 0 {
				t.Fatalf("%s, seed %d: missing %v", net.name, seed, got)
			}
			if v := sim.Violations(); len(v) > 0 {
				t.Fatalf("%s, seed %d: %v", net.name, seed, v)
			}
		}
	}
}

// Without failures, every message of naive flooding is acknowledged, and
// nothing is retransmitted: twice the messages of lesson 3.
func TestCostWithoutFailures(t *testing.T) {
	for _, net := range networks {
		ids := core.IDs("N", 12)
		topo := net.build(ids)
		links := 0
		for _, id := range ids {
			links += len(topo.Neighbors(id))
		}
		for seed := int64(1); seed <= 20; seed++ {
			cfg := config(ids, topo, seed)
			cfg.LogOutput = io.Discard
			sim := core.New(cfg)
			sim.Run()
			if got, want := sends(sim), 2*(links-(len(ids)-1)); got != want {
				t.Errorf("%s, seed %d: %d messages, want %d", net.name, seed, got, want)
			}
		}
	}
}

// A limit, for lesson 6: N2 crashes after forwarding the value to N3, which
// is down. When N2 restarts it has forgotten the value and that N3 never
// acknowledged it, and N1 has N2's ACK: nobody sends the value again, and
// N3, N4 and N5 never get it, although every node is up at the end.
func TestCrashErasesWhatANodeWaitsFor(t *testing.T) {
	ids := core.IDs("N", 6)
	cfg := config(ids, topology.Line(ids), 1)
	cfg.LogOutput = io.Discard
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.Failures = core.Schedule{
		{Node: "N3", At: 2, Until: 20}, // down when the value arrives, at t=3
		{Node: "N2", At: 5, Until: 6},  // crashes before retransmitting, at t=13
	}
	sim := core.New(cfg)
	sim.Run()
	want := []core.NodeID{"N3", "N4", "N5"}
	if got := missing(sim, ids); !slices.Equal(got, want) {
		t.Errorf("missing %v, want %v", got, want)
	}
}
