package main

import (
	"io"
	"slices"
	"testing"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/network"
	"github.com/lillo/diasim/pkg/topology"
)

// crashRun is the run of main: a line of six nodes, unit delays, and N2
// down from crash to recover.
func crashRun(crash, recover int64) *core.Simulator {
	nodes := core.Numbered("N", 6)
	cfg := config(nodes, topology.Line(nodes), 1)
	cfg.LogOutput = io.Discard
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.Failures = core.Schedule{{Node: nodes.ID("N2"), At: crash, Until: recover}}
	sim := core.New(cfg)
	sim.Run()
	return sim
}

// N2 is down when the value goes by: it never gets it, and nor does any
// node behind it, although at the end every node is up.
func TestCrashAtTheWrongTime(t *testing.T) {
	sim := crashRun(1, 10)
	want := []string{"N2", "N3", "N4", "N5"}
	if got := missing(sim); !slices.Equal(got, want) {
		t.Errorf("missing %v, want %v", got, want)
	}
	for _, id := range sim.Nodes().All() {
		if !sim.IsCorrect(id) {
			t.Errorf("%s is not up at the end", sim.Name(id))
		}
	}
}

// The same crash after N2 forwarded the value harms nobody.
func TestCrashAtAnotherTime(t *testing.T) {
	sim := crashRun(3, 10)
	if got := missing(sim); len(got) > 0 {
		t.Errorf("missing %v, want none", got)
	}
}

// With losses, redundancy helps: the full mesh never misses the value in
// these runs, the line often does.
func TestLosses(t *testing.T) {
	nodes := core.Numbered("N", 12)
	failed := func(build func(core.Nodes) *topology.Graph) int {
		n := 0
		for seed := int64(1); seed <= 100; seed++ {
			cfg := config(nodes, build(nodes), seed)
			cfg.LogOutput = io.Discard
			cfg.Loss = network.Bernoulli{P: 0.1}
			sim := core.New(cfg)
			sim.Run()
			if len(missing(sim)) > 0 {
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
