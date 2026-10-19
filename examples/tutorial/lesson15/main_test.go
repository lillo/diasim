package main

import (
	"testing"

	"github.com/lillo/diasim/pkg/experiment"
)

// The comparisons the lesson reads.
func TestComparison(t *testing.T) {
	c := campaign()
	res, err := c.Run(experiment.Options{})
	if err != nil {
		t.Fatal(err)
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
	// ...the pairs can: 14 pairs where only retry=4 is on time, none where
	// only retry=11 is. And retry=4 sends more messages in every pair.
	type pair struct{ onTime, messages [2]float64 }
	pairs := map[string]map[int]*pair{"loss": {}, "crash": {}}
	for _, r := range res.Runs {
		p := pairs[r.Scenario.String("failure")][r.Replica]
		if p == nil {
			p = &pair{}
			pairs[r.Scenario.String("failure")][r.Replica] = p
		}
		i := 0
		if r.Scenario.Int("retry") == 11 {
			i = 1
		}
		p.onTime[i], p.messages[i] = r.Obs["on_time"].Value, r.Obs["messages"].Value
	}
	only4, only11 := 0, 0
	for _, p := range pairs["crash"] {
		if p.onTime[0] == 1 && p.onTime[1] == 0 {
			only4++
		}
		if p.onTime[0] == 0 && p.onTime[1] == 1 {
			only11++
		}
	}
	if only4 != 14 || only11 != 0 {
		t.Errorf("on_time under crashes: only retry=4 in %d pairs, only retry=11 in %d; want 14 and 0", only4, only11)
	}
	for failure, ps := range pairs {
		for r, p := range ps {
			if p.messages[0] <= p.messages[1] {
				t.Errorf("%s, replica %d: retry=4 sent %v messages, retry=11 %v", failure, r, p.messages[0], p.messages[1])
			}
		}
	}
}
