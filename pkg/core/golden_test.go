package core_test

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/lillo/diasim/examples/broadcast/ackflood"
	"github.com/lillo/diasim/examples/broadcast/bracha"
	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/examples/consensus/raft"
	"github.com/lillo/diasim/examples/election/bully"
	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

// Golden regression tests: every example runs in a fixed set of scenarios
// and the complete trace (every log entry, at every level) and the final
// state of every node are compared with the files in testdata/golden.
//
// A change to the engine or to an example that is meant to preserve
// behaviour must leave these files unchanged. A change that is meant to
// alter behaviour regenerates them with
//
//	go test ./pkg/core -run TestGolden -update
//
// and the diff of testdata/golden is reviewed and committed with it.
//
// In the sequential engine the trace is compared line by line. In the
// parallel engine the entries of different logical processes are
// interleaved nondeterministically, so the trace is compared as a sorted
// multiset of entries.

var update = flag.Bool("update", false, "rewrite the golden files")

func goldenIDs(n int) []core.NodeID {
	ids := make([]core.NodeID, n)
	for i := range ids {
		ids[i] = core.NodeID(fmt.Sprintf("N%d", i))
	}
	return ids
}

type goldenScenario struct {
	name  string
	apply func(cfg *core.SimConfig, ids []core.NodeID)
}

var goldenScenarios = []goldenScenario{
	{"clean", func(*core.SimConfig, []core.NodeID) {}},
	{"crash_recover", func(cfg *core.SimConfig, ids []core.NodeID) {
		cfg.Failures = core.Schedule{{Node: ids[0], At: 25, Until: 90}, {Node: ids[6], At: 4, Until: 30}}
	}},
	{"crash_permanent", func(cfg *core.SimConfig, ids []core.NodeID) {
		cfg.Failures = core.Schedule{{Node: ids[1], At: 3}, {Node: ids[2], At: 3}}
	}},
	{"random_failures", func(cfg *core.SimConfig, ids []core.NodeID) {
		cfg.Failures = &core.FailureConfig{NodeFailureRate: 0.3, LinkFailureRate: 0.1,
			FailureDurationMin: 5, FailureDurationMax: 40, FirstFailureAfter: 2}
	}},
	{"byzantine", func(cfg *core.SimConfig, ids []core.NodeID) {
		cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: []core.NodeID{ids[5]},
			Adversary: adversary.Intercept(adversary.Equivocating{CorruptedValue: "evil", CorruptFraction: 0.5})}
	}},
}

func goldenAlgorithms(ids []core.NodeID) map[string]core.Algorithm {
	values := []any{"v1", "v2", "v3"}
	return map[string]core.Algorithm{
		"flooding_naive": &naiveflood.Algorithm{Initiator: ids[0], Value: "x"},
		"flooding":       &ackflood.Algorithm{Initiator: ids[0], Value: "x"},
		"bracha":         &bracha.Algorithm{Broadcaster: ids[0], Value: "x", F: 2},
		"bully":          &bully.Algorithm{Cluster: ids},
		"raft":           &raft.Algorithm{Initiator: ids[0], Values: values},
		"raft_pvcq":      &raft.Algorithm{Initiator: ids[0], Values: values, PreVote: true, CheckQuorum: true},
	}
}

var goldenOrder = []string{"flooding_naive", "flooding", "bracha", "bully", "raft", "raft_pvcq"}

func TestGolden(t *testing.T) {
	for _, algo := range goldenOrder {
		for _, topo := range []string{"ring", "mesh"} {
			if topo == "ring" && !strings.HasPrefix(algo, "flooding") {
				continue // Bracha, Bully and Raft assume a full mesh
			}
			for _, sc := range goldenScenarios {
				for _, mode := range []core.ExecutionMode{core.ModeSequential, core.ModeParallel} {
					name := fmt.Sprintf("%s_%s_%s_%s", algo, topo, sc.name, mode)
					t.Run(name, func(t *testing.T) {
						got := runGolden(algo, topo, sc, mode)
						checkGolden(t, name, got)
					})
				}
			}
		}
	}
}

func runGolden(algo, topo string, sc goldenScenario, mode core.ExecutionMode) string {
	ids := goldenIDs(7)
	g := topology.FullMesh(ids)
	if topo == "ring" {
		g = topology.Ring(ids)
	}
	cfg := core.SimConfig{
		Nodes: ids, Topology: g, Algorithm: goldenAlgorithms(ids)[algo],
		Delay: &core.SeededDelay{Min: 1, Max: 10}, Seed: 3,
		LogOutput: io.Discard, Mode: mode, MaxTime: 300,
	}
	sc.apply(&cfg, ids)
	sim := core.New(cfg)
	steps := sim.Run()

	lines := make([]string, 0)
	for _, e := range sim.Logger().Entries() {
		lines = append(lines, e.String())
	}
	if mode == core.ModeParallel {
		sort.Strings(lines)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "steps=%d\n", steps)
	b.WriteString(core.DumpNodes(sim))
	b.WriteString("--- trace\n")
	for _, l := range lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	return b.String()
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name+".txt")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing golden file (run with -update): %v", err)
	}
	if string(want) == got {
		return
	}
	wl, gl := strings.Split(string(want), "\n"), strings.Split(got, "\n")
	for i := 0; i < len(wl) || i < len(gl); i++ {
		var w, g string
		if i < len(wl) {
			w = wl[i]
		}
		if i < len(gl) {
			g = gl[i]
		}
		if w != g {
			t.Fatalf("%s differs from the golden file at line %d:\n want: %s\n  got: %s", name, i+1, w, g)
		}
	}
}

// TestEnginesEquivalent: the two engines must run the same execution — the
// same trace records, field by field (compared as a sorted multiset, since
// the parallel engine interleaves the records of different nodes), and the
// same final state — with every delay model, random ones included, and with
// a Byzantine adversary: every node draws from its own random streams.
func TestEnginesEquivalent(t *testing.T) {
	delays := map[string]func() core.DelayModel{
		"fixed":   func() core.DelayModel { return &core.FixedDelay{Min: 2, Max: 2} },
		"perlink": func() core.DelayModel { return &core.PerLinkDelay{Min: 1, Max: 6} },
		"seeded":  func() core.DelayModel { return &core.SeededDelay{Min: 1, Max: 6} },
	}
	for _, algo := range goldenOrder {
		for _, dname := range []string{"fixed", "perlink", "seeded"} {
			for _, sc := range goldenScenarios {
				name := fmt.Sprintf("%s_%s_%s", algo, dname, sc.name)
				t.Run(name, func(t *testing.T) {
					run := func(mode core.ExecutionMode) (string, []string) {
						ids := goldenIDs(7)
						cfg := core.SimConfig{
							Nodes: ids, Topology: topology.FullMesh(ids),
							Algorithm: goldenAlgorithms(ids)[algo], Delay: delays[dname](),
							Seed: 3, LogOutput: io.Discard, Mode: mode, MaxTime: 300,
						}
						sc.apply(&cfg, ids)
						sim := core.New(cfg)
						sim.Run()
						// Every field of every record, including message IDs,
						// delay keys and the event each record belongs to.
						var lines []string
						for _, r := range sim.Logger().Records() {
							if r.Kind != core.KindRun { // names the engine
								lines = append(lines, fmt.Sprintf("%+v", r))
							}
						}
						sort.Strings(lines)
						return core.DumpNodes(sim), lines
					}
					seqState, seqTrace := run(core.ModeSequential)
					parState, parTrace := run(core.ModeParallel)
					if seqState != parState {
						t.Errorf("final states differ:\nsequential:\n%s\nparallel:\n%s", seqState, parState)
					}
					if strings.Join(seqTrace, "\n") != strings.Join(parTrace, "\n") {
						for i := range seqTrace {
							if i >= len(parTrace) || seqTrace[i] != parTrace[i] {
								t.Fatalf("traces differ (%d vs %d entries) at sorted entry %d:\n seq: %s\n par: %s",
									len(seqTrace), len(parTrace), i, seqTrace[i], safeIndex(parTrace, i))
							}
						}
						t.Fatalf("traces differ: %d vs %d entries", len(seqTrace), len(parTrace))
					}
				})
			}
		}
	}
}

func safeIndex(s []string, i int) string {
	if i < len(s) {
		return s[i]
	}
	return "<none>"
}

// TestOutputsMatchState cross-checks the outputs the examples declare (C1b)
// with the final state the oracles read, in every golden scenario: the
// delivered value, the committed sequence and the recognised leader. Nodes
// that restarted are skipped: their state was reset, their outputs were
// not.
func TestOutputsMatchState(t *testing.T) {
	for _, algo := range goldenOrder {
		for _, sc := range goldenScenarios {
			for _, mode := range []core.ExecutionMode{core.ModeSequential, core.ModeParallel} {
				t.Run(fmt.Sprintf("%s_%s_%s", algo, sc.name, mode), func(t *testing.T) {
					ids := goldenIDs(7)
					cfg := core.SimConfig{
						Nodes: ids, Topology: topology.FullMesh(ids), Algorithm: goldenAlgorithms(ids)[algo],
						Delay: &core.SeededDelay{Min: 1, Max: 10}, Seed: 3,
						LogOutput: io.Discard, Mode: mode, MaxTime: 300,
					}
					sc.apply(&cfg, ids)
					sim := core.New(cfg)
					sim.Run()
					delivered := outputs.Deliver.Last(sim)
					leaders := outputs.Leader.Last(sim)
					for _, id := range ids {
						if sim.RestartCount(id) > 0 {
							continue
						}
						commits := outputs.Commit.Values(sim, id)
						var state any
						var ok bool
						switch algo {
						case "flooding_naive":
							state, ok = naiveflood.ReceivedValue(sim, id)
						case "flooding":
							state, ok = ackflood.ReceivedValue(sim, id)
						case "bracha":
							if bracha.Delivered(sim, id) {
								state, ok = bracha.DeliveredValue(sim, id)
							}
						case "bully":
							if l := bully.Leader(sim, id); l != "" && leaders[id] != l {
								t.Errorf("%s: leader output %q, state %q", id, leaders[id], l)
							}
						case "raft", "raft_pvcq":
							checkSeq(t, id, commits, raft.Committed(sim, id))
							if l := raft.CurrentLeader(sim, id); l != "" && leaders[id] != l {
								t.Errorf("%s: leader output %q, state %q", id, leaders[id], l)
							}
						}
						if got, out := delivered[id]; ok != out || got != state {
							t.Errorf("%s: delivered output %v (%v), state %v (%v)", id, got, out, state, ok)
						}
					}
					for _, v := range sim.Violations() {
						if sim.RestartCount(v.Node) == 0 {
							t.Errorf("violation on a node that never restarted: %+v", v)
						}
					}
				})
			}
		}
	}
}

func checkSeq(t *testing.T, id core.NodeID, outputs, state []any) {
	t.Helper()
	if fmt.Sprint(outputs) != fmt.Sprint(state) {
		t.Errorf("%s: commit outputs %v, committed state %v", id, outputs, state)
	}
}
