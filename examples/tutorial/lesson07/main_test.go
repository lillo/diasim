package main

import (
	"io"
	"slices"
	"testing"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/topology"
)

// ringRun runs flooding on a ring of six nodes, unit delays, with the given
// outages, the horizon at 200 and the given stop condition (nil: none).
func ringRun(outages core.Schedule, stop func([]core.NodeID) func(*core.Simulator) bool) (*core.Simulator, []core.NodeID) {
	ids := core.IDs("N", 6)
	cfg := config(ids, topology.Ring(ids), 1)
	cfg.LogOutput = io.Discard
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.Failures = outages
	cfg.MaxTime = 200
	if stop != nil {
		cfg.StopWhen = stop(ids)
	}
	sim := core.New(cfg)
	sim.Run()
	return sim, ids
}

var forGood = core.Schedule{{Node: "N2", At: 1}}

// With a node down permanently, only the horizon ends the run.
func TestHorizon(t *testing.T) {
	sim, ids := ringRun(forGood, nil)
	if sim.EndReason() != "max time" || sim.Time() > 200 {
		t.Errorf("ended at t=%d (%q), want the horizon", sim.Time(), sim.EndReason())
	}
	if got := missing(sim, ids); !slices.Equal(got, []core.NodeID{"N2"}) {
		t.Errorf("missing %v, want [N2]", got)
	}
}

// A stop condition ends it as soon as every live node has delivered.
func TestStopCondition(t *testing.T) {
	sim, ids := ringRun(forGood, everyLiveNodeDelivered)
	if sim.EndReason() != "stopped: StopWhen" || sim.Time() >= 10 {
		t.Errorf("ended at t=%d (%q), want an early stop", sim.Time(), sim.EndReason())
	}
	if got := missing(sim, ids); !slices.Equal(got, []core.NodeID{"N2"}) {
		t.Errorf("missing %v, want [N2]", got)
	}
}

// The trap: with N2 down until t=30, the same condition stops the run
// before N2 recovers, and N2 never delivers in it.
func TestStopTooEarly(t *testing.T) {
	sim, ids := ringRun(core.Schedule{{Node: "N2", At: 1, Until: 30}}, everyLiveNodeDelivered)
	if got := missing(sim, ids); !slices.Equal(got, []core.NodeID{"N2"}) || !sim.IsCrashed("N2") {
		t.Errorf("missing %v, N2 crashed %v: want the run stopped while N2 is down", got, sim.IsCrashed("N2"))
	}
	sim, _ = ringRun(core.Schedule{{Node: "N2", At: 1, Until: 30}}, everyNodeDelivered)
	if got := missing(sim, ids); len(got) > 0 || sim.Time() < 30 {
		t.Errorf("missing %v at t=%d: want every node, after N2 recovers", got, sim.Time())
	}
}
