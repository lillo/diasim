package core_test

import (
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/topology"
)

// Tests of the failure model (SimConfig.Failures): a Schedule of outages,
// several per node, merged when they overlap.

// failuresOf lists the crashes, recoveries and link failures of a run.
func failuresOf(sim *core.Simulator) []string {
	var out []string
	for _, r := range sim.Logger().Records() {
		switch r.Kind {
		case core.KindNodeCrash, core.KindNodeRecover:
			out = append(out, fmt.Sprintf("%d %v %s", r.Time, r.Kind, sim.Name(r.Node)))
		case core.KindLinkFail, core.KindLinkRecover:
			out = append(out, fmt.Sprintf("%d %v %s→%s", r.Time, r.Kind, sim.Name(r.From), sim.Name(r.To)))
		}
	}
	return out
}

// nodesAB, in api_test.go, are the nodes of these tests.
var (
	abA = nodesAB.ID("A")
	abB = nodesAB.ID("B")
)

func TestScheduleOutages(t *testing.T) {
	cases := []struct {
		name     string
		schedule core.Schedule
		want     []string
		restarts uint64
	}{
		{"twice", core.Schedule{{Node: abA, At: 3, Until: 6}, {Node: abA, At: 10, Until: 12}},
			[]string{"3 NODE_CRASH A", "6 NODE_RECOVER A", "10 NODE_CRASH A", "12 NODE_RECOVER A"}, 2},
		{"permanently", core.Schedule{{Node: abA, At: 3}},
			[]string{"3 NODE_CRASH A"}, 0},
		{"overlapping and touching merge", core.Schedule{{Node: abA, At: 5, Until: 12}, {Node: abA, At: 3, Until: 8}, {Node: abA, At: 12, Until: 15}},
			[]string{"3 NODE_CRASH A", "15 NODE_RECOVER A"}, 1},
		{"permanent absorbs what follows", core.Schedule{{Node: abA, At: 3}, {Node: abA, At: 5, Until: 9}},
			[]string{"3 NODE_CRASH A"}, 0},
		{"a link", core.Schedule{{Link: &core.Link{From: abA, To: abB}, At: 2, Until: 5}},
			[]string{"2 LINK_FAIL A→B", "5 LINK_RECOVER A→B"}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sim := runScripted(nodesAB, &scripted{}, func(c *core.SimConfig) {
				c.Failures = tc.schedule
			})
			expect(t, "failures", failuresOf(sim), tc.want)
			expect(t, "restarts of A", sim.RestartCount(abA), tc.restarts)
		})
	}
}

// A message sent on a failed link is lost.
func TestLinkOutageDropsMessages(t *testing.T) {
	algo := &scripted{start: func(n *core.Node) {
		if n.ID() == abA {
			n.SetTimer(1)
			n.SetTimer(4)
		}
	}, tick: func(n *core.Node) { n.Send(abB, "ping") }}
	sim := runScripted(nodesAB, algo, func(c *core.SimConfig) {
		c.Failures = core.Schedule{{Link: &core.Link{From: abA, To: abB}, At: 1, Until: 3}}
	})
	expect(t, "B", logOf(sim, "B", "MSG_DELIVER"), []string{"5 MSG_DELIVER from=A payload=ping"})
}

func TestInvalidOutagePanics(t *testing.T) {
	for _, o := range []core.Outage{
		{At: 3}, // neither node nor link
		{Node: abA, Link: &core.Link{From: abA, To: abB}, At: 3}, // both
		{Link: &core.Link{From: abA}, At: 3},                     // half a link
		{Node: abA, At: 5, Until: 5},                             // ends when it starts
		{Node: abA, At: -1},                                      // before the run
	} {
		t.Run(fmt.Sprintf("%+v", o), func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("no panic")
				}
			}()
			runScripted(nodesAB, &scripted{}, func(c *core.SimConfig) {
				c.Failures = core.Schedule{o}
			})
		})
	}
}

// badModel is a failure model that names a node that does not exist.
type badModel struct{}

func (badModel) Outages(nodes []core.NodeID, _ core.TopologyReader, _ *core.Rand) []core.Outage {
	return []core.Outage{{Node: 99, At: 1}}
}

// TestFailureModelsValidated: rates outside [0, 1] are refused by Validate,
// and outages of nodes that do not exist, from any failure model, by New,
// as invalid configurations (ErrConfig).
func TestFailureModelsValidated(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C")
	cfg := func(f core.FailureModel) core.SimConfig {
		return core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: idleAlgo{}, Failures: f, LogOutput: io.Discard}
	}
	for _, f := range []core.FailureModel{&core.FailureConfig{NodeFailureRate: 1.5}, &core.FailureConfig{LinkFailureRate: -0.1}} {
		if err := cfg(f).Validate(); !errors.Is(err, core.ErrConfig) {
			t.Errorf("%+v: Validate = %v", f, err)
		}
	}
	defer func() {
		if err, ok := recover().(error); !ok || !errors.Is(err, core.ErrConfig) {
			t.Errorf("a failure model naming node 99: New panicked with %v, want ErrConfig", err)
		}
	}()
	core.New(cfg(badModel{}))
}
