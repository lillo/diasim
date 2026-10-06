package main

import (
	"io"
	"testing"

	"diasim/pkg/core"
	"diasim/pkg/network"
	"diasim/pkg/topology"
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
	cfg.ScheduledCrashes = map[core.NodeID]int64{"N2": 1}
	cfg.ScheduledRecoveries = map[core.NodeID]int64{"N2": 10}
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
