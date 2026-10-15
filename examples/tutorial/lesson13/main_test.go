package main

import (
	"testing"

	"diasim/pkg/experiment"
)

// The comparisons the lesson reads.
func TestComparison(t *testing.T) {
	c := campaign()
	res, err := c.Run(experiment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	finding := func(analysis, group string) map[string]float64 {
		for _, f := range res.Findings {
			if f.Analysis == analysis && f.Group == group {
				return f.Values
			}
		}
		t.Fatalf("no finding %s for %s", analysis, group)
		return nil
	}
	cell := func(failure string, retry int) experiment.Stat {
		return res.Cell(experiment.Scenario{"failure": failure, "n": 12, "retry": retry}).Stats["on_time"]
	}
	// Under crashes, the two intervals of on_time overlap: compared one
	// beside the other, the two intervals cannot tell them apart...
	a, b := cell("crash", 4).Prop, cell("crash", 11).Prop
	if a.Lo > b.Hi {
		t.Errorf("on_time under crashes: [%v, %v] and [%v, %v] do not overlap", a.Lo, a.Hi, b.Lo, b.Hi)
	}
	// ...the paired test can.
	if p := finding("paired 4 vs 11 on_time", "failure=crash n=12")["p"]; p >= 0.01 {
		t.Errorf("paired on_time under crashes: p = %v, want < 0.01", p)
	}
	for _, failure := range []string{"loss", "crash"} {
		if p := finding("paired 4 vs 11 messages", "failure="+failure+" n=12")["p"]; p >= 0.01 {
			t.Errorf("paired messages under %s: p = %v", failure, p)
		}
	}
}
