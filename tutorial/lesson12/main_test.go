package main

import (
	"testing"

	"diasim/pkg/experiment"
)

// The findings the lesson reads.
func TestFindings(t *testing.T) {
	c := campaign()
	c.Analyses = append(c.Analyses,
		experiment.Threshold{Measure: "validity", Over: "f", Theory: brachaF},
		experiment.Coverage{Measure: "safe", Over: "f"},
	)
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
	for _, failure := range []string{"crash", "liar"} {
		group := "algorithm=bracha failure=" + failure + " n=10"
		for _, level := range []string{"0.50", "0.95"} {
			if v := finding("threshold validity at "+level, group); v["fstar"] != 3 || v["gap"] != 0 {
				t.Errorf("%s at %s: %v, want f* = 3, gap 0", group, level, v)
			}
		}
	}
	liar := "algorithm=bracha failure=liar n=10"
	if v := finding("coverage agreement", liar); v["coverage"] != 1 {
		t.Errorf("bracha, liars: agreement coverage %v, want 1", v["coverage"])
	}
	if v := finding("coverage safe", liar); v["coverage"] >= 1 {
		t.Errorf("bracha, liars: safe coverage %v, want less than 1", v["coverage"])
	}
}
