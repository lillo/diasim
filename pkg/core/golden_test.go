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

	"diasim/examples/bracha"
	"diasim/examples/bully"
	"diasim/examples/flooding"
	"diasim/examples/flooding_naive"
	"diasim/examples/raft"
	"diasim/examples/raft_robust"
	"diasim/pkg/core"
	"diasim/pkg/topology"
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
		cfg.ScheduledCrashes = map[core.NodeID]int64{ids[0]: 25, ids[6]: 4}
		cfg.ScheduledRecoveries = map[core.NodeID]int64{ids[0]: 90, ids[6]: 30}
	}},
	{"crash_permanent", func(cfg *core.SimConfig, ids []core.NodeID) {
		cfg.ScheduledCrashes = map[core.NodeID]int64{ids[1]: 3, ids[2]: 3}
	}},
	{"random_failures", func(cfg *core.SimConfig, ids []core.NodeID) {
		cfg.Failures = &core.FailureConfig{NodeFailureRate: 0.3, LinkFailureRate: 0.1,
			FailureDurationMin: 5, FailureDurationMax: 40, FirstFailureAfter: 2}
	}},
	{"byzantine", func(cfg *core.SimConfig, ids []core.NodeID) {
		cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: []core.NodeID{ids[5]},
			Adversary: core.EquivocatingAdversary{CorruptedValue: "evil", CorruptFraction: 0.5}}
	}},
}

func goldenAlgorithms(ids []core.NodeID) map[string]core.Algorithm {
	values := []any{"v1", "v2", "v3"}
	return map[string]core.Algorithm{
		"flooding_naive": &flooding_naive.Algorithm{Initiator: ids[0], Value: "x"},
		"flooding":       &flooding.Algorithm{Initiator: ids[0], Value: "x"},
		"bracha":         &bracha.Algorithm{Broadcaster: ids[0], Value: "x", F: 2},
		"bully":          &bully.Algorithm{Initiator: ids[0], Values: values},
		"raft":           &raft.Algorithm{Initiator: ids[0], Values: values},
		"raft_robust":    &raft_robust.Algorithm{Initiator: ids[0], Values: values},
	}
}

var goldenOrder = []string{"flooding_naive", "flooding", "bracha", "bully", "raft", "raft_robust"}

func TestGolden(t *testing.T) {
	for _, algo := range goldenOrder {
		for _, topo := range []string{"ring", "mesh"} {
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
