package raft_test

import (
	"fmt"
	"io"
	"testing"

	"github.com/lillo/diasim/examples/consensus/raft"
	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/metrics"
	"github.com/lillo/diasim/pkg/topology"
)

var values = []any{"v1", "v2", "v3"}

// nodes7 are the nodes of the runs of byzConfig, for the forged messages
// that name them.
var nodes7 = core.Numbered("N", 7)

// fakeLeader is the leader of the forged heartbeats: an ID that names no
// node of the run (as in internal/campaigns).
const fakeLeader core.NodeID = 1 << 30

// linkDelays delays the messages between the two sides of a cut.
type linkDelays struct {
	slow  map[core.NodeID]bool // one side of the cut
	delay int64
}

func (d linkDelays) Delay(from, to core.NodeID, _ any) int64 {
	if d.slow[from] != d.slow[to] {
		return d.delay
	}
	return 2
}

func config(n int, algo *raft.Algorithm) core.SimConfig {
	nodes := core.Numbered("N", n)
	ids := nodes.All()
	algo.Cluster = ids
	if algo.Initiator == core.NoNode {
		algo.Initiator = ids[0]
	}
	if algo.Values == nil {
		algo.Values = values
	}
	return core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: algo,
		Delay: &core.SeededDelay{Min: 1, Max: 5}, LogOutput: io.Discard, MaxTime: 3000,
	}
}

func run(cfg core.SimConfig) *core.Simulator {
	sim := core.New(cfg)
	sim.Run()
	return sim
}

// checkSafety checks the safety properties of Raft (Figure 3 of the paper)
// on a finished run.
func checkSafety(t *testing.T, sim *core.Simulator, ids []core.NodeID) {
	t.Helper()
	// Election Safety: at most one leader per term.
	leaders := map[int64]core.NodeID{}
	for _, id := range ids {
		for _, e := range sim.Emissions(id) {
			if e.Name != raft.Elected.Name() {
				continue
			}
			term := e.Value.(int64)
			if l, ok := leaders[term]; ok && l != id {
				t.Fatalf("Election Safety: %s and %s both leaders in term %d", sim.Name(l), sim.Name(id), term)
			}
			leaders[term] = id
		}
	}
	// Log Matching: same index and term ⇒ identical prefixes.
	for _, a := range ids {
		for _, b := range ids {
			la, lb := raft.Log(sim, a), raft.Log(sim, b)
			for i := 0; i < len(la) && i < len(lb); i++ {
				if la[i].Term == lb[i].Term && fmt.Sprint(la[:i+1]) != fmt.Sprint(lb[:i+1]) {
					t.Fatalf("Log Matching: %s and %s agree on the term of entry %d but not on the prefix", sim.Name(a), sim.Name(b), i+1)
				}
			}
		}
	}
	// State Machine Safety: no two servers apply different values at the
	// same position (crashed servers included: what they applied stays).
	pos := map[int]string{}
	for _, id := range ids {
		for i, v := range raft.Committed(sim, id) {
			if p, ok := pos[i]; ok && p != fmt.Sprint(v) {
				t.Fatalf("State Machine Safety: position %d is %s on one server, %v on %s", i, p, v, sim.Name(id))
			}
			pos[i] = fmt.Sprint(v)
		}
	}
	if _, v := metrics.LogViolation(sim, ids); v {
		t.Fatalf("State Machine Safety (metrics)")
	}
	// Leader Completeness: a live leader's log holds every applied value.
	if l := raft.LeaderID(sim, ids); l != core.NoNode {
		in := map[string]bool{}
		for _, e := range raft.Log(sim, l) {
			if !e.NoOp {
				in[fmt.Sprint(e.Value)] = true
			}
		}
		for _, v := range pos {
			if !in[v] {
				t.Fatalf("Leader Completeness: %v applied but not in the log of leader %s", v, sim.Name(l))
			}
		}
	}
}

// ── The counterexamples of the audit, now regression tests ──────────────────

// With 4 servers split 2-2 by slow links, no quorum of 3 can form: nobody
// is elected and nothing is committed (the old majority, (n+1)/2 = 2,
// elected a leader on each side in the same term).
func TestEvenClusterSplit(t *testing.T) {
	cfg := config(4, &raft.Algorithm{})
	cfg.Delay = linkDelays{slow: map[core.NodeID]bool{cfg.Nodes.ID("N2"): true, cfg.Nodes.ID("N3"): true}, delay: 10000}
	cfg.MaxTime = 1500
	sim := run(cfg)
	checkSafety(t, sim, cfg.Nodes.All())
	for _, id := range cfg.Nodes.All() {
		if len(raft.Committed(sim, id)) != 0 {
			t.Errorf("%s committed %v with half of the cluster", sim.Name(id), raft.Committed(sim, id))
		}
	}
}

// A server that crashes and restarts keeps its term, vote and log (stable
// storage): it cannot vote twice in a term, committed entries are not lost.
func TestRestartKeepsStableState(t *testing.T) {
	cfg := config(3, &raft.Algorithm{})
	cfg.Delay = linkDelays{slow: map[core.NodeID]bool{cfg.Nodes.ID("N2"): true}, delay: 10000}
	cfg.Failures = core.Schedule{{Node: cfg.Nodes.ID("N0"), At: 60}, {Node: cfg.Nodes.ID("N1"), At: 61, Until: 62}}
	sim := run(cfg)
	checkSafety(t, sim, cfg.Nodes.All())
	if len(raft.Committed(sim, cfg.Nodes.ID("N1"))) == 0 {
		t.Fatalf("nothing committed before the crashes")
	}
}

// A leader that crashes before committing, while everyone has the entries:
// the next leader commits them through its no-op entry.
func TestNoOpCommitsEarlierTerms(t *testing.T) {
	cfg := config(3, &raft.Algorithm{})
	cfg.Delay = &core.FixedDelay{Min: 2, Max: 2}
	for crash := int64(20); crash < 80; crash += 3 {
		c := cfg
		c.Algorithm = &raft.Algorithm{Cluster: cfg.Nodes.All(), Initiator: cfg.Nodes.ID("N2"), Values: values}
		c.Failures = core.Schedule{{Node: cfg.Nodes.ID("N0"), At: crash, Until: crash + 80}}
		c.StopWhen = raft.Done(c.Nodes.All(), values)
		sim := run(c)
		checkSafety(t, sim, c.Nodes.All())
		if !raft.AllCommitted(sim, c.Nodes.All(), values) {
			t.Errorf("crash at %d: not every value committed (%v)", crash, raft.Committed(sim, cfg.Nodes.ID("N1")))
		}
	}
}

// A server that is crashed when the others finish catches up when it
// recovers: servers never stop their timers.
func TestLateRecoveryCatchesUp(t *testing.T) {
	cfg := config(3, &raft.Algorithm{})
	cfg.Failures = core.Schedule{{Node: cfg.Nodes.ID("N2"), At: 5, Until: 400}}
	sim := run(cfg)
	checkSafety(t, sim, cfg.Nodes.All())
	if fmt.Sprint(raft.Committed(sim, cfg.Nodes.ID("N2"))) != fmt.Sprint(raft.Committed(sim, cfg.Nodes.ID("N0"))) || len(raft.Committed(sim, cfg.Nodes.ID("N2"))) != 3 {
		t.Errorf("N2 committed %v, N0 %v", raft.Committed(sim, cfg.Nodes.ID("N2")), raft.Committed(sim, cfg.Nodes.ID("N0")))
	}
	if raft.Term(sim, cfg.Nodes.ID("N0")) > 10 {
		t.Errorf("terms inflated to %d", raft.Term(sim, cfg.Nodes.ID("N0")))
	}
}

// ── Properties on many random runs ──────────────────────────────────────────

func TestSafetyUnderRandomFailures(t *testing.T) {
	runs := 0
	for _, n := range []int{3, 4, 5, 7} {
		for _, variant := range []raft.Algorithm{{}, {PreVote: true}, {PreVote: true, CheckQuorum: true}} {
			for seed := int64(1); seed <= 60; seed++ {
				v := variant
				cfg := config(n, &v)
				cfg.Seed = seed
				cfg.Delay = &core.SeededDelay{Min: 1, Max: 20}
				cfg.Failures = &core.FailureConfig{NodeFailureRate: 0.5, LinkFailureRate: 0.2,
					FailureDurationMin: 10, FailureDurationMax: 200, FirstFailureAfter: 5}
				sim := run(cfg)
				checkSafety(t, sim, cfg.Nodes.All())
				runs++
			}
		}
	}
	t.Logf("%d runs", runs)
}

func TestLivenessWithMinorityCrashed(t *testing.T) {
	for _, n := range []int{3, 4, 5, 7} {
		for seed := int64(1); seed <= 20; seed++ {
			cfg := config(n, &raft.Algorithm{})
			cfg.Seed = seed
			cfg.Delay = &core.SeededDelay{Min: 1, Max: 10}
			crashes := core.Schedule{}
			for _, id := range cfg.Nodes.All()[n-(n-1)/2:] { // a minority, never the client
				crashes = append(crashes, core.Outage{Node: id, At: 1 + seed%30})
			}
			cfg.Failures = crashes
			cfg.StopWhen = raft.Done(cfg.Nodes.All(), values)
			sim := run(cfg)
			checkSafety(t, sim, cfg.Nodes.All())
			if !raft.AllCommitted(sim, cfg.Nodes.All(), values) {
				t.Errorf("n=%d seed %d: not committed by t=%d", n, seed, sim.Time())
			}
		}
	}
}

// ── Pre-Vote and CheckQuorum ─────────────────────────────────────────────────

func elections(sim *core.Simulator, ids []core.NodeID) int {
	k := 0
	for _, id := range ids {
		for _, e := range sim.Emissions(id) {
			if e.Name == raft.Elected.Name() {
				k++
			}
		}
	}
	return k
}

// A server cut off by slow links keeps timing out. Without Pre-Vote its
// term grows, and when its messages arrive the leader steps down; with
// Pre-Vote it cannot win a pre-vote, its term stays, the leader stays.
func TestPreVoteStopsDisruption(t *testing.T) {
	count := map[bool]int{}
	for _, pre := range []bool{false, true} {
		cfg := config(5, &raft.Algorithm{PreVote: pre})
		cfg.Delay = linkDelays{slow: map[core.NodeID]bool{cfg.Nodes.ID("N4"): true}, delay: 150}
		cfg.MaxTime = 1000
		sim := run(cfg)
		checkSafety(t, sim, cfg.Nodes.All())
		count[pre] = elections(sim, cfg.Nodes.All())
	}
	if count[true] != 1 || count[false] <= 1 {
		t.Errorf("elections without Pre-Vote %d, with %d (want >1 and 1)", count[false], count[true])
	}
}

// isolate drops every message to and from a node after a given time.
type isolate struct {
	adversary.Base
	node core.NodeID
	from int64
}

func (a *isolate) OnSend(ctl core.Control, m core.InFlight) core.Fate {
	if ctl.Now() >= a.from && (m.From == a.node || m.To == a.node) {
		return core.Fate{Drop: true}
	}
	return core.Fate{}
}

// A leader cut off from everyone keeps believing it leads; with
// CheckQuorum it steps down within an election timeout.
func TestCheckQuorumStepsDown(t *testing.T) {
	for _, cq := range []bool{false, true} {
		cfg := config(5, &raft.Algorithm{CheckQuorum: cq})
		cfg.Algorithm.(*raft.Algorithm).Initiator = cfg.Nodes.ID("N4")
		cfg.Delay = &core.FixedDelay{Min: 2, Max: 2}
		cfg.MaxTime = 400
		cfg.Threat = core.ThreatModel{Drop: true}
		probe := run(cfg) // who is the first leader?
		first := raft.LeaderID(probe, cfg.Nodes.All())
		cfg.Byzantine = &core.ByzantineConfig{Adversary: &isolate{node: first, from: 100}}
		sim := run(cfg)
		checkSafety(t, sim, cfg.Nodes.All())
		stale := raft.CurrentLeader(sim, first) == first
		if cq == stale {
			t.Errorf("CheckQuorum=%v: the isolated leader %s still believes it leads: %v", cq, sim.Name(first), stale)
		}
	}
}

// ── Byzantine nodes (Raft does not tolerate them) ────────────────────────────

// byzConfig is a cluster of 7 with the timing of the campaigns: delays up
// to 10, election timeout ten times as much.
func byzConfig(seed int64, algo raft.Algorithm) core.SimConfig {
	algo.ElectionTimeout, algo.HeartbeatInterval, algo.RetryInterval = 100, 20, 100
	cfg := config(7, &algo)
	cfg.Seed = seed
	cfg.Delay = &core.SeededDelay{Min: 1, Max: 10}
	cfg.MaxTime = 1000
	cfg.StopWhen = raft.Done(cfg.Nodes.All(), values)
	return cfg
}

func correctCommitted(sim *core.Simulator, ids []core.NodeID) bool {
	for _, id := range ids {
		if sim.IsCorrect(id) && len(raft.Committed(sim, id)) < len(values) {
			return false
		}
	}
	return true
}

// A Byzantine server floods forged heartbeats (term 999, a leader that is
// no node). Plain Raft recovers: a candidate wins term 1000 and the forged messages,
// now of an old term, are rejected. With Pre-Vote and CheckQuorum the
// servers that "heard from the leader recently" refuse to vote (leader
// stickiness), and the forger answers every message with a new flood: no
// election succeeds, nothing is committed. Stickiness protects against
// correct servers that disrupt; it trusts heartbeats, and a forger turns it
// into a liveness attack (not in every run: it depends on how the messages
// interleave).
func TestForgedHeartbeatsFreezePreVote(t *testing.T) {
	forged := raft.AppendEntries{Term: 999, Leader: fakeLeader}
	committed := map[bool]int{}
	for seed := int64(1); seed <= 20; seed++ {
		for _, sticky := range []bool{false, true} {
			cfg := byzConfig(seed, raft.Algorithm{PreVote: sticky, CheckQuorum: sticky})
			cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: cfg.Nodes.IDs("N6"),
				Adversary: &adversary.ForgeAndFlood{ForgedValue: forged}}
			if correctCommitted(run(cfg), cfg.Nodes.All()) {
				committed[sticky]++
			}
		}
	}
	if committed[false] != 20 || committed[true] > 10 {
		t.Errorf("committed in 20 runs: plain Raft %d (want 20), with Pre-Vote/CheckQuorum %d (want at most 10)",
			committed[false], committed[true])
	}
	t.Logf("committed in 20 runs: plain Raft %d, with Pre-Vote/CheckQuorum %d", committed[false], committed[true])
}

// A Byzantine leader that equivocates — half of its messages carry an
// invented entry — gets it committed by some correct servers and not by
// others: State Machine Safety holds only with a correct leader.
func TestByzantineLeaderBreaksSafety(t *testing.T) {
	forged := raft.AppendEntries{Term: 1, Leader: nodes7.ID("N6"), Entries: []raft.Entry{{Term: 1, Value: "FAKE"}}}
	violated := 0
	for seed := int64(1); seed <= 50; seed++ {
		cfg := byzConfig(seed, raft.Algorithm{})
		cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: cfg.Nodes.IDs("N6"),
			Adversary: adversary.Intercept(adversary.Equivocating{CorruptedValue: forged, CorruptFraction: 0.5})}
		sim := run(cfg)
		var correct []core.NodeID
		for _, id := range cfg.Nodes.All() {
			if sim.IsCorrect(id) {
				correct = append(correct, id)
			}
		}
		if _, v := metrics.LogViolation(sim, correct); v {
			violated++
		}
	}
	if violated == 0 {
		t.Errorf("no safety violation in 50 runs under a Byzantine leader")
	}
	t.Logf("%d of 50 runs violate State Machine Safety", violated)
}
