package main

import (
	"io"
	"testing"

	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

// run runs flooding on six nodes, unit delays, with one Byzantine node and
// the given adversary.
func run(build func([]core.NodeID) *topology.Graph, byz core.NodeID, adv core.Adversary, maxTime int64) (*core.Simulator, []core.NodeID) {
	ids := core.IDs("N", 6)
	cfg := config(ids, build(ids), 1)
	cfg.LogOutput = io.Discard
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: []core.NodeID{byz}, Adversary: adv}
	cfg.MaxTime = maxTime
	sim := core.New(cfg)
	sim.Run()
	return sim, ids
}

// A Byzantine relay breaks integrity: correct nodes deliver a value the
// correct initiator never sent.
func TestByzantineRelay(t *testing.T) {
	sim, ids := run(topology.Line, "N3", adversary.Intercept(liar{Value: "evil"}), 0)
	if got := fooled(sim, ids, "hello"); len(got) != 2 {
		t.Errorf("fooled %v, want N4 and N5", got)
	}
}

// A Byzantine initiator breaks consistency: correct nodes deliver
// different values.
func TestByzantineInitiator(t *testing.T) {
	sim, ids := run(topology.Ring, "N0", adversary.Intercept(liar{Value: "evil", To: []core.NodeID{"N5"}}), 0)
	values := map[any]bool{}
	for _, id := range ids {
		if sim.IsCorrect(id) {
			values[outputs.Deliver.Values(sim, id)[0]] = true
		}
	}
	if len(values) != 2 {
		t.Errorf("correct nodes delivered %v, want two different values", values)
	}
}

// A silent Byzantine node looks crashed: its neighbours wait for its ACK
// forever, and only the horizon ends the run. On a ring the value goes
// round it.
func TestSilentLooksCrashed(t *testing.T) {
	sim, ids := run(topology.Ring, "N3", adversary.Intercept(adversary.Silent{}), 200)
	if sim.EndReason() != "max time" {
		t.Errorf("ended with %q, want the horizon", sim.EndReason())
	}
	if got := fooled(sim, ids, "hello"); len(got) > 0 {
		t.Errorf("fooled %v", got)
	}
	for _, id := range ids {
		if sim.IsCorrect(id) && len(outputs.Deliver.Values(sim, id)) == 0 {
			t.Errorf("%s did not deliver", id)
		}
	}
}
