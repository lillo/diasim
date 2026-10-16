package core_test

import (
	"bytes"
	"fmt"
	"io"
	"sort"
	"strings"
	"testing"

	"github.com/lillo/diasim/examples/broadcast/ackflood"
	"github.com/lillo/diasim/examples/consensus/raft"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/topology"
	"github.com/lillo/diasim/pkg/trace"
)

// Tests of the decision record and of replay (roadmap item C6b).

var bothModes = []core.ExecutionMode{core.ModeSequential, core.ModeParallel}

func expect(t *testing.T, what string, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func replayConfig(algo core.Algorithm, mode core.ExecutionMode) core.SimConfig {
	ids := goldenIDs(7)
	return core.SimConfig{
		Nodes: ids, Topology: topology.FullMesh(ids), Algorithm: algo,
		Delay: &core.SeededDelay{Min: 1, Max: 10}, Seed: 11,
		LogOutput: io.Discard, Mode: mode, MaxTime: 400,
		Failures: &core.FailureConfig{NodeFailureRate: 0.3, LinkFailureRate: 0.1,
			FailureDurationMin: 5, FailureDurationMax: 40, FirstFailureAfter: 2},
	}
}

func raftAlgo() core.Algorithm {
	ids := goldenIDs(7)
	return &raft.Algorithm{Initiator: ids[0], Values: []any{"v1", "v2", "v3"}}
}

// signature is a trace without its header (which names seed and engine),
// as a sorted multiset of records.
func signature(recs []core.Record) []string {
	var out []string
	for _, r := range recs {
		if r.Kind != core.KindRun {
			out = append(out, fmt.Sprintf("%+v", r))
		}
	}
	sort.Strings(out)
	return out
}

func sameTrace(t *testing.T, got, want []core.Record) {
	t.Helper()
	g, w := signature(got), signature(want)
	for i := range w {
		if i >= len(g) || g[i] != w[i] {
			t.Fatalf("traces differ (%d vs %d records) at sorted record %d:\n got:  %s\n want: %s", len(g), len(w), i, safeIndex(g, i), w[i])
		}
	}
	if len(g) != len(w) {
		t.Fatalf("replay has %d records, recorded run %d", len(g), len(w))
	}
}

// TestReplayReproducesRun: a run with random delays and random failures is
// recorded in the sequential engine and replayed — with another seed and
// another delay model, which the replay must ignore — in both engines. The
// replay is the same execution. (Without replay the parallel engine draws
// SeededDelay from other random streams.)
func TestReplayReproducesRun(t *testing.T) {
	orig := core.New(replayConfig(raftAlgo(), core.ModeSequential))
	orig.Run()
	recorded := orig.Logger().Records()
	d, err := core.DecisionsFrom(recorded)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Delays) == 0 || len(d.Schedule) == 0 {
		t.Fatalf("decisions: %d delays, %d failures", len(d.Delays), len(d.Schedule))
	}
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			cfg := replayConfig(raftAlgo(), mode)
			cfg.Seed, cfg.Delay, cfg.Failures, cfg.Replay = 999, &core.FixedDelay{Min: 3, Max: 3}, nil, d
			sim := core.New(cfg)
			sim.Run()
			if why := sim.Divergence(); why != "" {
				t.Fatalf("divergence: %s", why)
			}
			sameTrace(t, sim.Logger().Records(), recorded)
			expect(t, "committed", fmt.Sprint(raft.Committed(sim, "N3")), fmt.Sprint(raft.Committed(orig, "N3")))
		})
	}
}

// TestReplayFromJSON: the decisions survive the trip through a JSON Lines
// file (payloads are compared as text).
func TestReplayFromJSON(t *testing.T) {
	var buf bytes.Buffer
	w := trace.NewJSONWriter(&buf)
	cfg := replayConfig(raftAlgo(), core.ModeSequential)
	cfg.Trace = []core.Sink{w}
	orig := core.New(cfg)
	orig.Run()
	w.Close()
	recs, err := trace.ReadJSON(&buf)
	if err != nil {
		t.Fatal(err)
	}
	d, err := core.DecisionsFrom(recs)
	if err != nil {
		t.Fatal(err)
	}
	cfg = replayConfig(raftAlgo(), core.ModeSequential)
	cfg.Seed, cfg.Replay = 5, d
	sim := core.New(cfg)
	sim.Run()
	if why := sim.Divergence(); why != "" {
		t.Fatalf("divergence: %s", why)
	}
	sameTrace(t, sim.Logger().Records(), orig.Logger().Records())
}

// chatty wraps flooding and makes N2 send one extra message, or a
// different payload, when it first receives a message: the replay must
// notice.
type chatty struct {
	core.Algorithm
	change string // "extra" or "payload"
	done   bool
}

func (c *chatty) OnMessage(n *core.Node, m core.Message) {
	if n.ID() == "N2" && !c.done {
		c.done = true
		switch c.change {
		case "extra":
			n.Send("N4", ackflood.Msg{Kind: "FLOOD_HELLO"})
		case "payload":
			c.Algorithm.OnMessage(n, core.Message{From: m.From, To: m.To, Payload: ackflood.Msg{Kind: "FLOOD", Value: "changed"}})
			return
		}
	}
	c.Algorithm.OnMessage(n, m)
}

// pinger: N0 sends pings to N1 at times 1..count.
type pinger struct{ count int64 }

func (p pinger) OnStart(n *core.Node) {
	if n.ID() == "N0" {
		tA.Start(n, 1)
	}
}
func (pinger) OnMessage(*core.Node, core.Message) {}
func (p pinger) OnTick(n *core.Node) {
	n.Send("N1", fmt.Sprintf("ping %d", n.Now()))
	if n.Now() < p.count {
		tA.Start(n, 1)
	}
}

var tA = core.NewTimer("a")

func TestReplayDetectsDivergence(t *testing.T) {
	flood := func() core.Algorithm { return &ackflood.Algorithm{Initiator: "N0", Value: "x"} }
	record := func(algo core.Algorithm) *core.Decisions {
		cfg := replayConfig(algo, core.ModeSequential)
		cfg.Failures = nil
		sim := core.New(cfg)
		sim.Run()
		d, err := core.DecisionsFrom(sim.Logger().Records())
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	floodRun, pingRun := record(flood()), record(pinger{count: 5})
	cases := []struct {
		name     string
		decision *core.Decisions
		algo     func() core.Algorithm
		want     string
	}{
		// The extra message takes the place of the next recorded message on
		// its link, so it shows as a different payload there.
		{"extra message", floodRun, func() core.Algorithm { return &chatty{Algorithm: flood(), change: "extra"} }, "message 2 on N2→N4 has payload FLOOD(<nil>), recorded"},
		{"different payload", floodRun, func() core.Algorithm { return &chatty{Algorithm: flood(), change: "payload"} }, "has payload FLOOD(changed), recorded FLOOD(x)"},
		{"more messages", pingRun, func() core.Algorithm { return pinger{count: 7} }, "message 6 on N0→N1 was not sent in the recorded run"},
		{"fewer messages", pingRun, func() core.Algorithm { return pinger{count: 3} }, "2 messages of the recorded run were never sent"},
	}
	for _, tc := range cases {
		for _, mode := range bothModes {
			t.Run(tc.name+"/"+string(mode), func(t *testing.T) {
				cfg := replayConfig(tc.algo(), mode)
				cfg.Failures, cfg.Replay = nil, tc.decision
				sim := core.New(cfg)
				sim.Run()
				why := sim.Divergence()
				if !strings.Contains(why, tc.want) {
					t.Fatalf("divergence = %q, want it to mention %q", why, tc.want)
				}
				var divs []string
				var end core.Record
				for _, r := range sim.Logger().Records() {
					switch r.Kind {
					case core.KindDivergence:
						divs = append(divs, r.Text)
					case core.KindSimEnd:
						end = r
					}
				}
				expect(t, "DIVERGENCE records", divs, []string{why})
				if tc.name != "fewer messages" && !strings.Contains(end.Details(), "stopped: divergence") {
					t.Errorf("the run did not stop at the divergence: %s", end.Details())
				}
			})
		}
	}
}
