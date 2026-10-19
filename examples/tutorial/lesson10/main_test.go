package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
)

var nodes = core.Numbered("N", 8)

// recorded runs a seed and returns the run and its decisions.
func recorded(t *testing.T, seed int64) (*core.Simulator, *core.Decisions) {
	sim := core.New(config(nodes, seed))
	sim.Run()
	d, err := core.DecisionsFrom(sim.Logger().Records())
	if err != nil {
		t.Fatal(err)
	}
	return sim, d
}

// A replay is the recorded run, also with another seed and no failure
// model: the decisions come from the trace.
func TestReplayIsTheSameRun(t *testing.T) {
	seed := firstFailing(nodes)
	sim, d := recorded(t, seed)
	cfg := config(nodes, 999)
	cfg.Failures = nil
	cfg.Replay = d
	again := core.New(cfg)
	again.Run()
	if again.Divergence() != "" {
		t.Fatalf("divergence: %s", again.Divergence())
	}
	if !reflect.DeepEqual(sim.Violations(), again.Violations()) {
		t.Errorf("violations %v, recorded %v", again.Violations(), sim.Violations())
	}
	for _, id := range nodes.All() {
		if !reflect.DeepEqual(sim.Emissions(id), again.Emissions(id)) {
			t.Errorf("%s: outputs %v, recorded %v", sim.Name(id), again.Emissions(id), sim.Emissions(id))
		}
	}
}

// A change in what the algorithm sends stops the replay at the first
// difference: here, the value a restarted node forgot.
func TestReplayFindsTheFirstDifference(t *testing.T) {
	seed := firstFailing(nodes)
	_, d := recorded(t, seed)
	cfg := config(nodes, seed)
	cfg.Algorithm = &Flood{Initiator: nodes.ID("N0"), Value: "hello", Remember: true}
	cfg.Replay = d
	sim := core.New(cfg)
	sim.Run()
	if !strings.Contains(sim.Divergence(), "FLOOD(<nil>)") {
		t.Errorf("divergence %q, want a FLOOD(<nil>)", sim.Divergence())
	}
}

// The fix of lesson 6, on 50 seeds: no node delivers twice.
func TestFix(t *testing.T) {
	for seed := int64(1); seed <= 50; seed++ {
		cfg := config(nodes, seed)
		cfg.Algorithm = &Flood{Initiator: nodes.ID("N0"), Value: "hello", Remember: true, KeepValue: true}
		sim := core.New(cfg)
		sim.Run()
		if v := sim.Violations(); len(v) > 0 {
			t.Fatalf("seed %d: %v", seed, v)
		}
		for _, id := range nodes.All() {
			if sim.IsCorrect(id) && len(outputs.Deliver.Values(sim, id)) == 0 {
				t.Fatalf("seed %d: %s did not deliver", seed, sim.Name(id))
			}
		}
	}
}
