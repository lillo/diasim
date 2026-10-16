package main

import (
	"testing"

	"github.com/lillo/diasim/pkg/experiment"
)

// More runs give a narrower interval around about the same fraction.
func TestMoreRunsNarrowerInterval(t *testing.T) {
	prev := 2.0
	for _, runs := range []int{10, 100, 1000} {
		p := validity("naive", 1, runs).Prop
		if w := p.Hi - p.Lo; w >= prev {
			t.Errorf("%d runs: width %.3f, not narrower than %.3f", runs, w, prev)
		} else {
			prev = w
		}
		if p.Lo > 0.69 || p.Hi < 0.69 {
			t.Errorf("%d runs: [%.2f, %.2f] does not contain 0.69", runs, p.Lo, p.Hi)
		}
	}
}

// 100 runs out of 100 do not give certainty.
func TestNoFailureIsNotCertainty(t *testing.T) {
	p := validity("bracha", 3, 100).Prop
	if p.Successes != 100 || p.Lo >= 1 || p.Lo < 0.95 {
		t.Errorf("bracha, 3 liars: %d/100, lower end %.3f; want 100/100 and a lower end in [0.95, 1)", p.Successes, p.Lo)
	}
}

// Sequential stopping gives more runs to the scenarios near 0.5.
func TestSequentialStopping(t *testing.T) {
	c := campaign("naive", experiment.Range("f", 0, 5),
		experiment.Replications{Min: 100, Max: 1000, HalfWidth: 0.05})
	res, err := c.Run(experiment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	runs := func(f int) int {
		return res.Cell(experiment.Scenario{"algorithm": "naive", "failure": "liar", "n": 10, "f": f}).Runs
	}
	if runs(0) != 100 || runs(2) <= 100 {
		t.Errorf("runs: f=0 %d, want 100; f=2 %d, want more than 100", runs(0), runs(2))
	}
}
