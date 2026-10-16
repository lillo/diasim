package main

import (
	"testing"

	"github.com/lillo/diasim/pkg/experiment"
)

// The campaign, with 20 replications per point: the facts the lesson reads
// in the table.
func TestCampaign(t *testing.T) {
	c := campaign()
	c.Replications = experiment.Replications{Min: 20}
	res, err := c.Run(experiment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p := func(algo, failure string, f int, measure string) float64 {
		return res.Cell(experiment.Scenario{"algorithm": algo, "failure": failure, "n": 10, "f": f}).Stats[measure].Prop.P
	}
	for f := 0; f <= 5; f++ {
		if p("naive", "crash", f, "validity") != 1 {
			t.Errorf("naive, %d crashes: validity %v, want 1 on a full mesh", f, p("naive", "crash", f, "validity"))
		}
	}
	if p("naive", "liar", 1, "validity") == 1 {
		t.Error("naive, one liar: validity 1, want some runs fooled")
	}
	if p("reliable", "crash", 1, "terminated") != 0 {
		t.Error("reliable, one permanent crash: some runs ended by themselves")
	}
	for f := 0; f <= 3; f++ {
		if p("bracha", "liar", f, "validity") != 1 {
			t.Errorf("bracha, %d liars: validity %v, want 1 up to F = 3", f, p("bracha", "liar", f, "validity"))
		}
	}
}
