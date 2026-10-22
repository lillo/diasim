package adversary_test

import (
	"fmt"
	"io"
	"testing"

	"github.com/lillo/diasim/examples/broadcast/bracha"
	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/examples/consensus/raft"
	"github.com/lillo/diasim/examples/election/bully"
	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

func ids(n int) core.Nodes { return core.Numbered("N", n) }

func run(t *testing.T, cfg core.SimConfig) *core.Simulator {
	t.Helper()
	if cfg.Delay == nil {
		cfg.Delay = &core.SeededDelay{Min: 1, Max: 5}
	}
	cfg.LogOutput = io.Discard
	sim := core.New(cfg)
	sim.Run()
	return sim
}

func refusals(sim *core.Simulator) int {
	n := 0
	for _, r := range sim.Logger().Records() {
		if r.Kind == core.KindAdvRefused {
			n++
		}
	}
	return n
}

// delivered returns the values delivered by the correct nodes.
func delivered(sim *core.Simulator, nodes core.Nodes) map[any]int {
	out := map[any]int{}
	last := outputs.Deliver.Last(sim)
	for _, id := range nodes.All() {
		if v, ok := last[id]; ok && sim.IsCorrect(id) {
			out[v]++
		}
	}
	return out
}

// TestSplitBrainBracha: a Byzantine broadcaster with a coordinated coalition
// tells half of the correct nodes "x" and the other half "y". Bracha's
// reliable broadcast (configured for f = 2 out of n = 7) keeps agreement
// while the coalition has at most 2 nodes, and loses it with 3.
func TestSplitBrainBracha(t *testing.T) {
	lie := func(p any, g int) any {
		if m, ok := p.(bracha.Msg); ok {
			m.Value = []string{"x", "y"}[g]
			return m
		}
		return p
	}
	nodes := ids(7)
	for _, tc := range []struct {
		coalition []core.NodeID
		agree     bool
	}{
		{nodes.IDs("N0", "N6"), true},
		{nodes.IDs("N0", "N5", "N6"), false},
	} {
		broken := 0
		for seed := int64(1); seed <= 10; seed++ {
			sim := run(t, core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Seed: seed,
				Algorithm: &bracha.Algorithm{Broadcaster: nodes.ID("N0"), Value: "v", F: 2},
				Byzantine: &core.ByzantineConfig{FixedByzantineNodes: tc.coalition, Adversary: &adversary.SplitBrain{Lie: lie}}})
			if len(delivered(sim, nodes)) > 1 {
				broken++
			}
		}
		if tc.agree && broken > 0 {
			t.Errorf("coalition %v: agreement broken in %d of 10 runs", names(nodes, tc.coalition), broken)
		}
		if !tc.agree && broken == 0 {
			t.Errorf("coalition %v: agreement never broken", names(nodes, tc.coalition))
		}
	}
}

// TestChaseLeaderRaft: every leader Raft elects is corrupted and silenced,
// until the budget runs out; the next leader then finishes the job. The
// initiator, which forwards the values to the leader, is N6: N0, whose
// election timeout is the shortest, is the first leader to be chased.
func TestChaseLeaderRaft(t *testing.T) {
	nodes := ids(7)
	values := []any{"a", "b", "c"}
	chase := &adversary.ChaseLeader{}
	sim := run(t, core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Seed: 3, MaxTime: 3000,
		Algorithm: &raft.Algorithm{Initiator: nodes.ID("N6"), Values: values},
		Byzantine: &core.ByzantineConfig{Adversary: chase, Budget: core.Budget{Corruptions: 2}}})
	if len(chase.Chased) != 2 {
		t.Fatalf("chased %v, want two leaders", names(nodes, chase.Chased))
	}
	final := adversary.CurrentLeader(viewOf(sim))
	if final == core.NoNode || final == chase.Chased[0] || final == chase.Chased[1] {
		t.Errorf("final leader %q, chased %v", sim.Name(final), names(nodes, chase.Chased))
	}
	// Every correct node commits the same log with all the values. Not
	// necessarily in the order they were submitted: the initiator forwards
	// the uncommitted values again to each new leader (Raft guarantees the
	// same log everywhere, not the clients' order).
	var first []any
	for _, id := range nodes.All() {
		if !sim.IsCorrect(id) {
			continue
		}
		c := raft.Committed(sim, id)
		if first == nil {
			first = c
		}
		if fmt.Sprint(c) != fmt.Sprint(first) || len(c) != len(values) {
			t.Errorf("%s committed %v, first %v", sim.Name(id), c, first)
		}
	}
}

// viewOf is a minimal View over a finished run, enough for CurrentLeader.
type finished struct {
	core.View
	sim   *core.Simulator
	nodes []core.NodeID
}

func viewOf(sim *core.Simulator) core.View { return finished{sim: sim, nodes: sim.Nodes().All()} }

func (f finished) Correct() []core.NodeID {
	var out []core.NodeID
	for _, id := range f.nodes {
		if f.sim.IsCorrect(id) {
			out = append(out, id)
		}
	}
	return out
}

func (f finished) Emissions(id core.NodeID) []core.Emission { return f.sim.Emissions(id) }

// TestNetEclipse: the victim never gets the flooded value while the
// adversary owns its links; with reliable channels (the BFT model) the
// attack is refused.
func TestNetEclipse(t *testing.T) {
	nodes := ids(6)
	for _, drop := range []bool{true, false} {
		sim := run(t, core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Seed: 2,
			Algorithm: &naiveflood.Algorithm{Initiator: nodes.ID("N0"), Value: "v"},
			Threat:    core.ThreatModel{Drop: drop},
			Byzantine: &core.ByzantineConfig{Adversary: &adversary.NetEclipse{Victim: nodes.ID("N3")}}})
		_, got := outputs.Deliver.Last(sim)[nodes.ID("N3")]
		if drop && (got || len(delivered(sim, nodes)) != 1 || delivered(sim, nodes)["v"] != 5) {
			t.Errorf("eclipse: victim delivered %v, others %v", got, delivered(sim, nodes))
		}
		if !drop && (!got || refusals(sim) == 0) {
			t.Errorf("reliable channels: victim delivered %v, refusals %d", got, refusals(sim))
		}
	}
}

// TestReplayBracha: replayed messages are delivered again and marked in the
// trace; Bracha's state machine ignores them (no violation, agreement kept).
func TestReplayBracha(t *testing.T) {
	nodes := ids(7)
	for _, allowed := range []bool{true, false} {
		sim := run(t, core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Seed: 4,
			Algorithm: &bracha.Algorithm{Broadcaster: nodes.ID("N0"), Value: "v", F: 2},
			Threat:    core.ThreatModel{Replay: allowed},
			Byzantine: &core.ByzantineConfig{Adversary: &adversary.Replay{After: 3}}})
		replayed := 0
		for _, r := range sim.Logger().Records() {
			if r.Kind == core.KindMsgDeliver && r.Text == "replayed" {
				replayed++
			}
		}
		if allowed && (replayed == 0 || len(sim.Violations()) != 0 || delivered(sim, nodes)["v"] != 7) {
			t.Errorf("replay: %d replayed, violations %v, delivered %v", replayed, sim.Violations(), delivered(sim, nodes))
		}
		if !allowed && (replayed != 0 || refusals(sim) == 0) {
			t.Errorf("no replay in the threat model: %d replayed, %d refusals", replayed, refusals(sim))
		}
	}
}

// sendsPerInstant counts the messages each node sends at each time.
type sendsPerInstant map[core.NodeID]map[int64]int

func (c sendsPerInstant) Emit(r core.Record) {
	if r.Kind == core.KindMsgSend { // (a puppet's send also has a BYZ_SEND record)
		if c[r.Node] == nil {
			c[r.Node] = map[int64]int{}
		}
		c[r.Node][r.Time]++
	}
}

// ForgeAndFlood floods at most once per unit of time: against Bully, whose
// correct processes answer forged COORDINATORs with elections, an unbounded
// flood made tens of millions of events in 100 units of time.
func TestForgeAndFloodBounded(t *testing.T) {
	nodes := ids(31)
	byz := nodes.IDs("N27", "N28", "N29")
	counts := sendsPerInstant{}
	sim := core.New(core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
		Algorithm: &bully.Algorithm{Cluster: nodes.All(), MaxDelay: 10},
		Delay:     &core.SeededDelay{Min: 1, Max: 10}, Seed: 1, LogOutput: io.Discard,
		DiscardTrace: true, Trace: []core.Sink{counts}, MaxTime: 200,
		Byzantine: &core.ByzantineConfig{FixedByzantineNodes: byz,
			Adversary: &adversary.ForgeAndFlood{ForgedValue: bully.Coordinator{}}},
	})
	steps := sim.Run()
	for _, b := range byz {
		if len(counts[b]) == 0 {
			t.Errorf("%s never flooded", sim.Name(b))
		}
		for at, k := range counts[b] {
			if k > nodes.Len()-1 {
				t.Fatalf("%s sent %d messages at t=%d, more than one flood", sim.Name(b), k, at)
			}
		}
	}
	if steps > 500000 {
		t.Errorf("%d events in 200 units of time", steps)
	}
	t.Logf("%d events", steps)
}

// names returns the names of the given nodes, for messages.
func names(nodes core.Nodes, ids []core.NodeID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = nodes.Name(id)
	}
	return out
}

// TestStrategiesReusable: an adversary value can serve several runs: Start
// resets what it remembered, so a second run with the same value is the
// same execution as a run with a new one.
func TestStrategiesReusable(t *testing.T) {
	nodes := ids(7)
	trace := func(sim *core.Simulator) string {
		var b []byte
		for r := range sim.Logger().All() {
			b = fmt.Appendf(b, "%d %s\n", r.Event, r.Entry(sim.Nodes()))
		}
		return string(b)
	}
	cases := map[string]struct {
		cfg func(adv core.Adversary) core.SimConfig
		new func() core.Adversary
	}{
		"ForgeAndFlood": {func(adv core.Adversary) core.SimConfig {
			return core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), MaxTime: 60,
				Algorithm: &bully.Algorithm{Cluster: nodes.All(), MaxDelay: 5},
				Byzantine: &core.ByzantineConfig{FixedByzantineNodes: nodes.IDs("N6"), Adversary: adv}}
		}, func() core.Adversary { return &adversary.ForgeAndFlood{ForgedValue: bully.Coordinator{}} }},
		"Replay": {func(adv core.Adversary) core.SimConfig {
			// the horizon cuts the run with replays still to do
			return core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Threat: core.ThreatModel{Replay: true}, MaxTime: 4,
				Algorithm: &bracha.Algorithm{Broadcaster: nodes.ID("N0"), Value: "v", F: 2},
				Byzantine: &core.ByzantineConfig{Adversary: adv}}
		}, func() core.Adversary { return &adversary.Replay{After: 3} }},
		"ChaseLeader": {func(adv core.Adversary) core.SimConfig {
			return core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), MaxTime: 1500,
				Algorithm: &raft.Algorithm{Initiator: nodes.ID("N6"), Values: []any{"a"}},
				Byzantine: &core.ByzantineConfig{Adversary: adv, Budget: core.Budget{Corruptions: 2}}}
		}, func() core.Adversary { return &adversary.ChaseLeader{} }},
	}
	for name, tc := range cases {
		reused, fresh := tc.new(), tc.new()
		run(t, tc.cfg(reused))
		// What the run did, and what the adversary says it did.
		again := trace(run(t, tc.cfg(reused))) + fmt.Sprintf("%+v", reused)
		first := trace(run(t, tc.cfg(fresh))) + fmt.Sprintf("%+v", fresh)
		if again != first {
			t.Errorf("%s: a second run with the same adversary differs from a run with a new one", name)
		}
	}
}
