package main

import (
	"testing"

	"github.com/lillo/diasim/pkg/experiment"
)

// The lower ends the lesson reads: where each row drops below 0.5.
func TestLowerEnds(t *testing.T) {
	c := campaign()
	res, err := c.Run(experiment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	// fstar is the largest f up to which the lower end of validity is at
	// least 0.5, as thresholds.py computes it.
	fstar := func(algorithm, failure string) int {
		last := -1
		for f := 0; f <= 5; f++ {
			s := experiment.Scenario{"algorithm": algorithm, "failure": failure, "n": 10, "f": f}
			if res.Cell(s).Stats["validity"].Prop.Lo < 0.5 {
				break
			}
			last = f
		}
		return last
	}
	for _, tc := range []struct {
		algorithm, failure string
		want               int
	}{
		{"naive", "crash", 5}, {"naive", "liar", 1},
		{"reliable", "crash", 5}, {"reliable", "liar", 1},
		{"bracha", "crash", 3}, {"bracha", "liar", 3},
	} {
		if got := fstar(tc.algorithm, tc.failure); got != tc.want {
			t.Errorf("%s, %s: f* = %d, want %d", tc.algorithm, tc.failure, got, tc.want)
		}
	}
}
