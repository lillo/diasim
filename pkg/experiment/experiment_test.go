package experiment_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"diasim/examples/broadcast/naiveflood"
	"diasim/pkg/core"
	"diasim/pkg/experiment"
	"diasim/pkg/faults"
	"diasim/pkg/outputs"
	"diasim/pkg/topology"
)

// simulation is the simulation a student would have written first: flooding
// on n nodes, the last f crash at t=1.
func simulation(n, f int) core.SimConfig {
	ids := core.IDs("N", n)
	return core.SimConfig{
		Nodes: ids, Topology: topology.FullMesh(ids),
		Algorithm: &naiveflood.Algorithm{Initiator: "N0", Value: "v"},
		Delay:     &core.SeededDelay{Min: 1, Max: 6},
		Failures:  faults.Crash(ids[n-f:], 1),
		MaxTime:   500,
	}
}

// everyone: every correct node delivered "v".
func everyone() experiment.Measure {
	return experiment.ProportionOf("everyone", func(r experiment.Run) bool {
		got := outputs.Deliver.Last(r.Sim)
		for _, id := range r.Correct() {
			if got[id] != "v" {
				return false
			}
		}
		return true
	})
}

func latency() experiment.Measure {
	return experiment.TimeOf("last_delivery", func(r experiment.Run) (float64, bool) {
		last := -1.0
		for _, id := range r.Correct() {
			for _, e := range r.Sim.Emissions(id) {
				if e.Name == "deliver" && float64(e.Time) > last {
					last = float64(e.Time)
				}
			}
		}
		return last, last >= 0
	})
}

func simple() experiment.Campaign {
	return experiment.Campaign{
		Name:         "flooding",
		Seed:         7,
		Parameters:   []experiment.Parameter{experiment.Ints("n", 5, 9), experiment.Range("f", 0, 3)},
		Skip:         func(p experiment.Scenario) bool { return p.Int("f") >= p.Int("n") },
		Build:        func(p experiment.Scenario) core.SimConfig { return simulation(p.Int("n"), p.Int("f")) },
		Measures:     []experiment.Measure{everyone(), latency(), experiment.Messages(), experiment.Terminated()},
		Replications: experiment.Replications{Min: 20},
	}
}

func TestDesignAndRuns(t *testing.T) {
	c := simple()
	res, err := c.Run(experiment.Options{Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cells) != 8 || len(res.Runs) != 160 {
		t.Fatalf("%d cells, %d runs", len(res.Cells), len(res.Runs))
	}
	first := res.Cells[0].Scenario
	if first.Int("n") != 5 || first.Int("f") != 0 || res.Cells[1].Scenario.Int("f") != 1 {
		t.Errorf("design order: %v, %v", first, res.Cells[1].Scenario)
	}
	cell := res.Cell(experiment.Scenario{"n": 9, "f": 0})
	if st := cell.Stats["everyone"]; st.Prop.P != 1 || st.N != 20 {
		t.Errorf("no faults: everyone %+v", st.Prop)
	}
	if st := cell.Stats["messages"]; st.Sum.Mean != 8+8*7 { // the initiator to all, every other node to all but the sender
		t.Errorf("messages = %v, want 64", st.Sum.Mean)
	}
	if m, ok := cell.Stats["last_delivery"].Median(); !ok || m < 1 || m > 12 {
		t.Errorf("median last delivery %v %v", m, ok)
	}
	// The same campaign on 8 workers gives the same runs.
	var a, b bytes.Buffer
	res.WriteRuns(&a)
	c2 := simple()
	res2, _ := c2.Run(experiment.Options{Workers: 8})
	res2.WriteRuns(&b)
	if a.String() != b.String() {
		t.Errorf("results depend on the number of workers")
	}
}

func TestOneReopensARun(t *testing.T) {
	c := simple()
	res, _ := c.Run(experiment.Options{})
	p := experiment.Scenario{"n": 9, "f": 3}
	for _, r := range res.Runs {
		if r.Scenario.Int("n") == 9 && r.Scenario.Int("f") == 3 && r.Replica == 13 {
			sim := c.One(p, 13)
			if sim.Time() != r.End || len(sim.Logger().Records()) == 0 {
				t.Errorf("One: end %d, campaign %d", sim.Time(), r.End)
			}
			return
		}
	}
	t.Fatal("replica 13 not found")
}

func TestSeedsAndSequentialStopping(t *testing.T) {
	c := simple()
	c.Replications = experiment.Seeds(42, 59, 76)
	res, _ := c.Run(experiment.Options{})
	if res.Runs[0].Seed != 42 || res.Runs[2].Seed != 76 || len(res.Runs) != 24 {
		t.Errorf("seeds: %d runs, first seed %d", len(res.Runs), res.Runs[0].Seed)
	}
	// A coin: half the runs succeed. Sequential stopping keeps adding
	// replicas (batches of 20) until the interval is within ±0.1, or 400.
	coin := experiment.Campaign{
		Name: "coin", Seed: 1,
		Parameters: []experiment.Parameter{experiment.Ints("n", 3)},
		Build:      func(p experiment.Scenario) core.SimConfig { return simulation(3, 0) },
		Measures: []experiment.Measure{
			experiment.ProportionOf("heads", func(r experiment.Run) bool { return r.Replica%2 == 0 }),
		},
		Replications: experiment.Replications{Min: 20, Max: 400, HalfWidth: 0.1},
	}
	res, _ = coin.Run(experiment.Options{})
	n := len(res.Runs)
	if n < 80 || n > 120 {
		t.Errorf("coin: %d replicas, want about 100", n)
	}
	sure := simple()
	sure.Replications = experiment.Replications{Min: 20, Max: 400, HalfWidth: 0.1}
	sure.Skip = func(p experiment.Scenario) bool { return p.Int("f") > 0 }
	res, _ = sure.Run(experiment.Options{})
	if len(res.Runs) != 2*20 { // two scenarios, f = 0 always succeeds: Wilson(20/20) is [0.84, 1], half-width 0.08
		t.Errorf("certain outcome: %d replicas", len(res.Runs))
	}
}

func TestAnalyses(t *testing.T) {
	c := experiment.Campaign{
		Name: "thresholds", Seed: 3,
		Parameters: []experiment.Parameter{experiment.Strings("variant", "strong", "weak"), experiment.Range("f", 0, 6)},
		Build:      func(p experiment.Scenario) core.SimConfig { return simulation(4, 0) },
		Measures: []experiment.Measure{
			// strong holds up to f = 4, weak up to f = 2 and then half of the time
			experiment.ProportionOf("ok", func(r experiment.Run) bool {
				f := r.Scenario.Int("f")
				if r.Scenario.String("variant") == "strong" {
					return f <= 4
				}
				return f <= 2 || r.Replica%2 == 0
			}),
			experiment.ValueOf("cost", func(r experiment.Run) float64 {
				if r.Scenario.String("variant") == "strong" {
					return 10
				}
				return 5
			}),
		},
		Replications: experiment.Replications{Min: 100},
		Analyses: []experiment.Analysis{
			experiment.Threshold{Measure: "ok", Over: "f", Theory: func(p experiment.Scenario) int { return 3 }},
			experiment.Coverage{Measure: "ok", Over: "f"},
			experiment.Paired{Measure: "ok", Parameter: "variant", A: "strong", B: "weak"},
			experiment.Paired{Measure: "cost", Parameter: "variant", A: "strong", B: "weak"},
		},
	}
	res, _ := c.Run(experiment.Options{})
	got := map[string]string{}
	for _, f := range res.Findings {
		got[f.Analysis+" "+f.Group] = f.Text
	}
	want := map[string]string{
		"threshold ok at 0.95 variant=strong": "f* = 4, theory 3, gap +1",
		"threshold ok at 0.95 variant=weak":   "f* = 2, theory 3, gap -1",
		"coverage ok variant=strong":          "0.667 [0.628, 0.703] (400/600 runs with faults)",
		"coverage ok variant=weak":            "0.667 [0.628, 0.703] (400/600 runs with faults)",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
	paired := got["paired strong vs weak ok f=5"]
	if !strings.Contains(paired, "only strong holds in 0, only weak in 50; McNemar p = 4.219e-12") {
		t.Errorf("paired ok at f=5: %s", paired)
	}
	if !strings.Contains(got["paired strong vs weak cost f=0"], "strong higher in 100") {
		t.Errorf("paired cost: %s", got["paired strong vs weak cost f=0"])
	}
}

// TestStringParameters: string parameters chosen in Build with a switch,
// and the files a campaign writes.
func TestStringParameters(t *testing.T) {
	c := experiment.Campaign{
		Name: "switch", Seed: 5,
		Parameters: []experiment.Parameter{experiment.Strings("failure", "none", "crash"), experiment.Ints("n", 6), experiment.Ints("f", 2)},
		Build: func(s experiment.Scenario) core.SimConfig {
			ids := core.IDs("N", s.Int("n"))
			cfg := core.SimConfig{Nodes: ids, Topology: topology.Ring(ids),
				Algorithm: &naiveflood.Algorithm{Initiator: "N0", Value: "v"},
				Delay:     &core.FixedDelay{Min: 1, Max: 1}, MaxTime: 500}
			switch s.String("failure") {
			case "none":
			case "crash":
				cfg.Failures = faults.Crash(ids[len(ids)-s.Int("f"):], 1)
			default:
				panic("unknown failure")
			}
			return cfg
		},
		Measures:     []experiment.Measure{everyone(), experiment.Messages()},
		Replications: experiment.Replications{Min: 3},
	}
	dir := t.TempDir()
	res, err := c.Run(experiment.Options{Out: dir})
	if err != nil {
		t.Fatal(err)
	}
	none := res.Cell(experiment.Scenario{"failure": "none", "n": 6, "f": 2})
	crash := res.Cell(experiment.Scenario{"failure": "crash", "n": 6, "f": 2})
	// Ring of 6: without faults 6 nodes forward once to 1 or 2 neighbours.
	if none.Stats["everyone"].Prop.P != 1 || crash.Stats["everyone"].Prop.P != 1 {
		t.Errorf("everyone: none %v, crash %v", none.Stats["everyone"].Prop.P, crash.Stats["everyone"].Prop.P)
	}
	if none.Stats["messages"].Sum.Mean <= crash.Stats["messages"].Sum.Mean {
		t.Errorf("messages: none %v, crash %v", none.Stats["messages"].Sum.Mean, crash.Stats["messages"].Sum.Mean)
	}
	for _, name := range []string{"runs.jsonl", "summary.csv", "summary.md", "campaign.json"} {
		if fi, err := os.Stat(filepath.Join(dir, name)); err != nil || fi.Size() == 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	var decl map[string]any
	data, _ := os.ReadFile(filepath.Join(dir, "campaign.json"))
	if json.Unmarshal(data, &decl) != nil || decl["name"] != "switch" || decl["runs"].(float64) != 6 {
		t.Errorf("campaign.json: %s", data)
	}
}

// A campaign without Build is refused.
func TestBuildRequired(t *testing.T) {
	c := simple()
	c.Build = nil
	if _, err := c.Run(experiment.Options{}); err == nil || !strings.Contains(err.Error(), "Build") {
		t.Errorf("err = %v, want a missing Build", err)
	}
}

// A measure that does not apply to a scenario (every observation missing) is
// shown as n/a, not as an empty interval.
func TestMeasureNotApplicable(t *testing.T) {
	c := simple()
	c.Parameters = []experiment.Parameter{experiment.Ints("n", 5), experiment.Ints("f", 0)}
	c.Replications = experiment.Replications{Min: 3}
	c.Measures = []experiment.Measure{experiment.ProportionWhere("never", func(experiment.Run) (bool, bool) { return false, false })}
	res, err := c.Run(experiment.Options{Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	var md, csv bytes.Buffer
	res.WriteSummary(&md)
	res.WriteSummaryCSV(&csv)
	if !strings.Contains(md.String(), "| 5 | 0 | 3 | n/a |") {
		t.Errorf("summary:\n%s", md.String())
	}
	if !strings.HasSuffix(strings.TrimSpace(csv.String()), "5,0,3,,,,0") {
		t.Errorf("csv:\n%s", csv.String())
	}
}

// A campaign without a horizon is refused: its runs are unattended, and an
// algorithm with heartbeats would never end.
func TestHorizonRequired(t *testing.T) {
	c := simple()
	c.Build = func(p experiment.Scenario) core.SimConfig {
		cfg := simulation(p.Int("n"), p.Int("f"))
		cfg.MaxTime = 0
		return cfg
	}
	if _, err := c.Run(experiment.Options{Workers: 1}); err == nil || !strings.Contains(err.Error(), "MaxTime") {
		t.Errorf("no horizon: %v", err)
	}
}

// Reanalyze rebuilds the summary from runs.jsonl: the same aggregates, and
// the analyses of the declaration it is given.
func TestReanalyze(t *testing.T) {
	dir := t.TempDir()
	c := simple()
	res, err := c.Run(experiment.Options{Out: dir, Workers: 4})
	if err != nil {
		t.Fatal(err)
	}
	var before bytes.Buffer
	res.WriteSummaryCSV(&before)

	c2 := simple()
	c2.Analyses = []experiment.Analysis{experiment.Threshold{Measure: "everyone", Over: "f", Level: 0.5}}
	res2, err := c2.Reanalyze(dir)
	if err != nil {
		t.Fatal(err)
	}
	var after bytes.Buffer
	res2.WriteSummaryCSV(&after)
	if before.String() != after.String() {
		t.Errorf("aggregates differ:\n%s\n%s", before.String(), after.String())
	}
	if len(res2.Findings) != 2 || !strings.HasPrefix(res2.Findings[0].Analysis, "threshold everyone at 0.50") {
		t.Errorf("findings %+v", res2.Findings)
	}
	md, _ := os.ReadFile(filepath.Join(dir, "summary.md"))
	if !strings.Contains(string(md), "threshold everyone at 0.50") {
		t.Errorf("summary.md not rewritten")
	}
	// The runs of another campaign are refused.
	c3 := simple()
	c3.Measures = append(c3.Measures, experiment.Steps())
	if _, err := c3.Reanalyze(dir); err == nil {
		t.Errorf("runs without the measure steps accepted")
	}
}

// A threshold skips the values where its measure does not apply, and is not
// reported when the measure applies only without faults.
func TestThresholdSkipsInapplicable(t *testing.T) {
	c := simple()
	c.Parameters = []experiment.Parameter{experiment.Ints("n", 9), experiment.Range("f", 0, 4)}
	c.Replications = experiment.Replications{Min: 20}
	c.Measures = []experiment.Measure{
		// holds everywhere it applies, does not apply at f = 2
		experiment.ProportionWhere("gappy", func(r experiment.Run) (bool, bool) { return true, r.Scenario.Int("f") != 2 }),
		// applies only without faults
		experiment.ProportionWhere("faultless", func(r experiment.Run) (bool, bool) { return true, r.Scenario.Int("f") == 0 }),
	}
	c.Analyses = []experiment.Analysis{
		experiment.Threshold{Measure: "gappy", Over: "f", Level: 0.5},
		experiment.Threshold{Measure: "faultless", Over: "f", Level: 0.5},
	}
	res, err := c.Run(experiment.Options{Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Findings) != 1 || res.Findings[0].Text != "f* = 4" {
		t.Errorf("findings %+v", res.Findings)
	}
}
