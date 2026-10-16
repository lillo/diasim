package main

import (
	"io"
	"testing"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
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

// lineRun runs flooding on a line of six nodes, unit delays, with the given
// outages.
func lineRun(outages core.Schedule) (*core.Simulator, []core.NodeID) {
	ids := core.IDs("N", 6)
	cfg := config(ids, topology.Line(ids), 1)
	cfg.LogOutput = io.Discard
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.Failures = outages
	sim := core.New(cfg)
	sim.Run()
	return sim, ids
}

// The first problem of lesson 5: a restarted initiator delivered twice.
func TestRestartedInitiatorDeliversOnce(t *testing.T) {
	sim, ids := lineRun(core.Schedule{{Node: "N0", At: 1, Until: 3}})
	if v := sim.Violations(); len(v) > 0 {
		t.Errorf("violations: %v", v)
	}
	if got := missing(sim, ids); len(got) > 0 {
		t.Errorf("missing %v", got)
	}
}

// The second problem of lesson 5, turned around: N2 restarts with the
// value, and sends it again to N3.
func TestCrashErasesWhatANodeWaitsFor(t *testing.T) {
	sim, ids := lineRun(core.Schedule{
		{Node: "N3", At: 2, Until: 20},
		{Node: "N2", At: 5, Until: 6},
	})
	if got := missing(sim, ids); len(got) > 0 {
		t.Errorf("missing %v, want none", got)
	}
}

// The specification under crashes and losses: every node up at the end
// delivers the initiator's value (validity), and no node delivers twice (no
// duplication: a second delivery is a violation of the once output).
func TestRandomFailures(t *testing.T) {
	ids := core.IDs("N", 12)
	for _, net := range networks {
		for seed := int64(1); seed <= 100; seed++ {
			sim := core.New(withFailures(config(ids, net.build(ids), seed)))
			sim.Run()
			for _, id := range ids {
				if !sim.IsCorrect(id) {
					continue // FailureConfig always recovers: never here
				}
				if got := outputs.Deliver.Values(sim, id); len(got) == 0 || got[0] != "hello" {
					t.Fatalf("%s, seed %d: %s delivered %v", net.name, seed, id, got)
				}
			}
			if v := sim.Violations(); len(v) > 0 {
				t.Fatalf("%s, seed %d: %v", net.name, seed, v)
			}
		}
	}
}

// A restart costs messages: the node sends the value to every neighbour
// again, and they acknowledge it.
func TestRestartCost(t *testing.T) {
	quiet, _ := lineRun(nil)
	restart, _ := lineRun(core.Schedule{{Node: "N3", At: 20, Until: 25}})
	if got, want := sends(restart)-sends(quiet), 4; got != want {
		t.Errorf("the restart of N3 costs %d messages, want %d (2 copies, 2 ACKs)", got, want)
	}
}
