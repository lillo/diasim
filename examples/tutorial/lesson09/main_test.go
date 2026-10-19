package main

import (
	"testing"

	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
)

var seven = core.Numbered("N", 7) // n = 7, F = 2

// runWith runs Bracha with the given Byzantine nodes and adversary (none if
// coalition is empty).
func runWith(seed int64, coalition []string, adv core.Adversary) *core.Simulator {
	cfg := config(seven, 2, seed)
	if len(coalition) > 0 {
		cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: seven.IDs(coalition...), Adversary: adv}
	}
	sim := core.New(cfg)
	sim.Run()
	return sim
}

// Without faults every node delivers, with (n-1)(2n+1) messages: the SEND
// to the others, and an ECHO and a READY from every node to the others.
func TestNoFaults(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		sim := runWith(seed, nil, nil)
		if o := outcome(sim); o["hello"] != 7 {
			t.Fatalf("seed %d: %v", seed, o)
		}
		if got, want := sim.Count(core.KindMsgSend), (7-1)*(2*7+1); got != want {
			t.Fatalf("seed %d: %d messages, want %d", seed, got, want)
		}
	}
}

// F liars do not break validity nor integrity: every correct node
// delivers the initiator's value, and only that.
func TestLiars(t *testing.T) {
	for seed := int64(1); seed <= 100; seed++ {
		sim := runWith(seed, []string{"N5", "N6"}, adversary.Intercept(liar{Value: "evil"}))
		if o := outcome(sim); o["hello"] != 5 {
			t.Fatalf("seed %d: %v", seed, o)
		}
	}
}

// With the initiator in a coalition of F, consistency holds: the correct
// nodes all deliver the same value, or none does.
func TestByzantineInitiator(t *testing.T) {
	for seed := int64(1); seed <= 100; seed++ {
		sim := runWith(seed, []string{"N0", "N6"}, splitBrain())
		if o := outcome(sim); o["hello"] > 0 && o["evil"] > 0 {
			t.Fatalf("seed %d: correct nodes disagree: %v", seed, o)
		}
	}
}

// A coalition of F+1 is beyond what the algorithm tolerates: it splits the
// correct nodes.
func TestCoalitionTooLarge(t *testing.T) {
	split := 0
	for seed := int64(1); seed <= 100; seed++ {
		sim := runWith(seed, []string{"N0", "N5", "N6"}, splitBrain())
		if o := outcome(sim); o["hello"] > 0 && o["evil"] > 0 {
			split++
		}
	}
	if split == 0 {
		t.Error("a coalition of F+1 never split the correct nodes")
	}
}

// n > 3F is checked at the start.
func TestResilienceCheck(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("6 nodes with F = 2 started")
		}
	}()
	six := core.Numbered("N", 6)
	core.New(config(six, 2, 1)).Run()
}
