package campaigns

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/lillo/diasim/pkg/core"
)

// TestReferenceScenarios is the regression test on the scenarios of the
// reference campaigns: every algorithm and failure of both campaigns, on N
// nodes, for f in {0, 1, 5, 10, 15, 20} and the first two seeds. For each
// run it
// records the number of steps, the number of trace records and a SHA-256 of
// the trace as text (each record as the text log prints it, with the event
// that caused it: Record.Entry), in testdata/scenarios.txt. The text leaves
// out some fields — the position of a message among its sender's and on its
// link — which a change of the numbering alone would not alter. A change that must not alter the executions
// leaves the file unchanged; an intended change regenerates it with
//
//	go test ./internal/campaigns -update
//
// and the campaigns are then run again.

var update = flag.Bool("update", false, "rewrite testdata/scenarios.txt")

type run struct {
	name string
	cfg  func() core.SimConfig
}

func scenarioRuns() []run {
	var runs []run
	fs := []int{0, 1, 5, 10, 15, 20}
	for _, failure := range BroadcastFailures {
		for _, algo := range BroadcastAlgorithms {
			for _, f := range fs {
				for _, seed := range Seeds[:2] {
					algo, failure, f, seed := algo, failure, f, seed
					runs = append(runs, run{fmt.Sprintf("broadcast %s %s f=%d seed=%d", algo, failure, f, seed),
						func() core.SimConfig { cfg := Broadcast(N, algo, failure, f); cfg.Seed = seed; return cfg }})
				}
			}
		}
	}
	for _, failure := range ElectionFailures {
		for _, algo := range ElectionAlgorithms {
			for _, f := range fs {
				for _, seed := range Seeds[:2] {
					algo, failure, f, seed := algo, failure, f, seed
					runs = append(runs, run{fmt.Sprintf("election %s %s f=%d seed=%d", algo, failure, f, seed),
						func() core.SimConfig { cfg := Election(N, algo, failure, f); cfg.Seed = seed; return cfg }})
				}
			}
		}
	}
	return runs
}

// fingerprint runs a scenario and summarizes its trace.
func fingerprint(r run) string {
	sim := core.New(r.cfg())
	steps := sim.Run()
	// The fingerprint hashes the trace as text, by name, with the event that
	// caused each record: what happened, independent of how the simulator
	// represents records and nodes.
	h := sha256.New()
	ns, records := sim.Nodes(), 0
	for rec := range sim.Logger().All() {
		fmt.Fprintf(h, "%d %s\n", rec.Event, rec.Entry(ns))
		records++
	}
	return fmt.Sprintf("%s steps=%d records=%d sha=%x", r.name, steps, records, h.Sum(nil)[:12])
}

func TestReferenceScenarios(t *testing.T) {
	if testing.Short() {
		t.Skip("runs 252 simulations of the reference campaigns")
	}
	runs := scenarioRuns()
	lines := make([]string, len(runs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for i, r := range runs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, r run) {
			defer wg.Done()
			defer func() { <-sem }()
			lines[i] = fingerprint(r)
		}(i, r)
	}
	wg.Wait()
	got := strings.Join(lines, "\n") + "\n"

	const path = "testdata/scenarios.txt"
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing %s (run with -update): %v", path, err)
	}
	wl := strings.Split(string(want), "\n")
	changed := 0
	for i, l := range lines {
		if i >= len(wl) || wl[i] != l {
			if changed < 10 {
				w := "<none>"
				if i < len(wl) {
					w = wl[i]
				}
				t.Errorf("scenario changed:\n want: %s\n  got: %s", w, l)
			}
			changed++
		}
	}
	if changed > 0 {
		t.Fatalf("%d of %d reference scenarios changed", changed, len(lines))
	}
}
