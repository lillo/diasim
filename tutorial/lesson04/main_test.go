package main

import (
	"io"
	"slices"
	"testing"

	"diasim/pkg/core"
	"diasim/pkg/network"
	"diasim/pkg/topology"
)

// crashRun is the run of main: a line of six nodes, unit delays, and N2
// down from crash to recover.
func crashRun(crash, recover int64) (*core.Simulator, []core.NodeID) {
	ids := core.IDs("N", 6)
	cfg := config(ids, topology.Line(ids), 1)
	cfg.LogOutput = io.Discard
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.ScheduledCrashes = map[core.NodeID]int64{"N2": crash}
	cfg.ScheduledRecoveries = map[core.NodeID]int64{"N2": recover}
	sim := core.New(cfg)
	sim.Run()
	return sim, ids
}

// N2 is down when the value goes by: it never gets it, and nor does any
// node behind it, although at the end every node is up.
func TestCrashAtTheWrongTime(t *testing.T) {
	sim, ids := crashRun(1, 10)
	want := []core.NodeID{"N2", "N3", "N4", "N5"}
	if got := missing(sim, ids); !slices.Equal(got, want) {
		t.Errorf("missing %v, want %v", got, want)
	}
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			t.Errorf("%s is not up at the end", id)
		}
	}
}

// The same crash after N2 forwarded the value harms nobody.
func TestCrashAtAnotherTime(t *testing.T) {
	sim, ids := crashRun(3, 10)
	if got := missing(sim, ids); len(got) > 0 {
		t.Errorf("missing %v, want none", got)
	}
}

// With losses, redundancy helps: the full mesh never misses the value in
// these runs, the line often does.
func TestLosses(t *testing.T) {
	ids := core.IDs("N", 12)
	failed := func(build func([]core.NodeID) *topology.Graph) int {
		n := 0
		for seed := int64(1); seed <= 100; seed++ {
			cfg := config(ids, build(ids), seed)
			cfg.LogOutput = io.Discard
			cfg.Loss = network.Bernoulli{P: 0.1}
			sim := core.New(cfg)
			sim.Run()
			if len(missing(sim, ids)) > 0 {
				n++
			}
		}
		return n
	}
	line, mesh := failed(topology.Line), failed(topology.FullMesh)
	if line == 0 || mesh != 0 {
		t.Errorf("line failed %d runs, mesh %d: want some and none", line, mesh)
	}
}
