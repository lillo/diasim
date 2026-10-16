package core_test

import (
	"fmt"
	"testing"

	"github.com/lillo/diasim/pkg/core"
)

// Tests of the failure model (SimConfig.Failures): a Schedule of outages,
// several per node, merged when they overlap. Every test runs in both
// engines.

// failuresOf lists the crashes, recoveries and link failures of a run.
func failuresOf(sim *core.Simulator) []string {
	var out []string
	for _, r := range sim.Logger().Records() {
		switch r.Kind {
		case core.KindNodeCrash, core.KindNodeRecover:
			out = append(out, fmt.Sprintf("%d %v %s", r.Time, r.Kind, r.Node))
		case core.KindLinkFail, core.KindLinkRecover:
			out = append(out, fmt.Sprintf("%d %v %s→%s", r.Time, r.Kind, r.From, r.To))
		}
	}
	return out
}

func TestScheduleOutages(t *testing.T) {
	cases := []struct {
		name     string
		schedule core.Schedule
		want     []string
		restarts uint64
	}{
		{"twice", core.Schedule{{Node: "A", At: 3, Until: 6}, {Node: "A", At: 10, Until: 12}},
			[]string{"3 NODE_CRASH A", "6 NODE_RECOVER A", "10 NODE_CRASH A", "12 NODE_RECOVER A"}, 2},
		{"permanently", core.Schedule{{Node: "A", At: 3}},
			[]string{"3 NODE_CRASH A"}, 0},
		{"overlapping and touching merge", core.Schedule{{Node: "A", At: 5, Until: 12}, {Node: "A", At: 3, Until: 8}, {Node: "A", At: 12, Until: 15}},
			[]string{"3 NODE_CRASH A", "15 NODE_RECOVER A"}, 1},
		{"permanent absorbs what follows", core.Schedule{{Node: "A", At: 3}, {Node: "A", At: 5, Until: 9}},
			[]string{"3 NODE_CRASH A"}, 0},
		{"a link", core.Schedule{{From: "A", To: "B", At: 2, Until: 5}},
			[]string{"2 LINK_FAIL A→B", "5 LINK_RECOVER A→B"}, 0},
	}
	for _, tc := range cases {
		for _, mode := range bothModes {
			t.Run(tc.name+"/"+string(mode), func(t *testing.T) {
				sim := runScripted(mode, nodeIDs("A", "B"), &scripted{}, func(c *core.SimConfig) {
					c.Failures = tc.schedule
				})
				expect(t, "failures", failuresOf(sim), tc.want)
				expect(t, "restarts of A", sim.RestartCount("A"), tc.restarts)
			})
		}
	}
}

// A message sent on a failed link is lost.
func TestLinkOutageDropsMessages(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			algo := &scripted{start: func(n *core.Node) {
				if n.ID() == "A" {
					n.SetTimer(1)
					n.SetTimer(4)
				}
			}, tick: func(n *core.Node) { n.Send("B", "ping") }}
			sim := runScripted(mode, nodeIDs("A", "B"), algo, func(c *core.SimConfig) {
				c.Failures = core.Schedule{{From: "A", To: "B", At: 1, Until: 3}}
			})
			expect(t, "B", logOf(sim, "B", "MSG_DELIVER"), []string{"5 MSG_DELIVER from=A payload=ping"})
		})
	}
}

func TestInvalidOutagePanics(t *testing.T) {
	for _, o := range []core.Outage{
		{At: 3},                                // neither node nor link
		{Node: "A", From: "A", To: "B", At: 3}, // both
		{From: "A", At: 3},                     // half a link
		{Node: "A", At: 5, Until: 5},           // ends when it starts
		{Node: "A", At: -1},                    // before the run
	} {
		t.Run(fmt.Sprintf("%+v", o), func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("no panic")
				}
			}()
			runScripted(core.ModeSequential, nodeIDs("A", "B"), &scripted{}, func(c *core.SimConfig) {
				c.Failures = core.Schedule{o}
			})
		})
	}
}
