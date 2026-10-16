package main

import (
	"testing"

	"github.com/lillo/diasim/pkg/experiment"
)

// Beyond F, agreement always holds; validity never; safe tells the two
// cases apart.
func TestBeyondF(t *testing.T) {
	c := campaign()
	res, err := c.Run(experiment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		failure string
		f       int
		safe    float64
	}{
		{"crash", 4, 1}, {"crash", 5, 1}, {"liar", 4, 0}, {"liar", 5, 1},
	} {
		st := res.Cell(experiment.Scenario{"algorithm": "bracha", "failure": tc.failure, "n": 10, "f": tc.f}).Stats
		if st["validity"].Prop.P != 0 || st["agreement"].Prop.P != 1 || st["safe"].Prop.P != tc.safe {
			t.Errorf("%s, f=%d: validity %v, agreement %v, safe %v; want 0, 1, %v", tc.failure, tc.f,
				st["validity"].Prop.P, st["agreement"].Prop.P, st["safe"].Prop.P, tc.safe)
		}
	}
}
