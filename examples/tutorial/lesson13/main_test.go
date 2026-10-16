package main

import (
	"testing"

	"diasim/pkg/experiment"
)

// The thresholds the lesson reads.
func TestThresholds(t *testing.T) {
	c := campaign()
	res, err := c.Run(experiment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{
		"algorithm=naive failure=crash n=10":    5,
		"algorithm=naive failure=liar n=10":     1,
		"algorithm=reliable failure=crash n=10": 5,
		"algorithm=reliable failure=liar n=10":  1,
		"algorithm=bracha failure=crash n=10":   3,
		"algorithm=bracha failure=liar n=10":    3,
	}
	if len(res.Findings) != len(want) {
		t.Fatalf("%d findings, want %d", len(res.Findings), len(want))
	}
	for _, f := range res.Findings {
		if f.Values["fstar"] != want[f.Group] {
			t.Errorf("%s: f* = %v, want %v", f.Group, f.Values["fstar"], want[f.Group])
		}
		if _, ok := f.Values["theory"]; ok && f.Values["gap"] != 0 {
			t.Errorf("%s: gap %v, want 0", f.Group, f.Values["gap"])
		}
	}
}
