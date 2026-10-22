package experiment_test

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/experiment"
	"github.com/lillo/diasim/pkg/faults"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

// simulation is the simulation a student would have written first: flooding
// on n nodes, the last f crash at t=1.
func simulation(n, f int) core.SimConfig {
	nodes := core.Numbered("N", n)
	ids := nodes.All()
	return core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
		Algorithm: &naiveflood.Algorithm{Initiator: nodes.ID("N0"), Value: "v"},
		Delay:     &core.SeededDelay{Min: 1, Max: 6},
		Failures:  faults.Crash(ids[n-f:], 1),
		MaxTime:   500,
	}
}

// everyone: every correct node delivered "v".
func everyone() experiment.Measure {
	return experiment.ProportionOf("everyone", func(r experiment.Run) bool {
		got := outputs.Deliver.Last(r.Sim)
		for _, id := range r.Up() {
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
		for _, id := range r.Up() {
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

// TestStringParameters: string parameters chosen in Build with a switch,
// and the files a campaign writes.
func TestStringParameters(t *testing.T) {
	c := experiment.Campaign{
		Name: "switch", Seed: 5,
		Parameters: []experiment.Parameter{experiment.Strings("failure", "none", "crash"), experiment.Ints("n", 6), experiment.Ints("f", 2)},
		Build: func(s experiment.Scenario) core.SimConfig {
			nodes := core.Numbered("N", s.Int("n"))
			ids := nodes.All()
			cfg := core.SimConfig{Nodes: nodes, Topology: topology.Ring(nodes),
				Algorithm: &naiveflood.Algorithm{Initiator: nodes.ID("N0"), Value: "v"},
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

// Two measures with the same name, or a measure named like a parameter, are
// refused: the second would overwrite the first in the results.
func TestMeasureNamesDistinct(t *testing.T) {
	c := simple()
	c.Measures = append(c.Measures, experiment.Messages())
	if _, err := c.Run(experiment.Options{}); err == nil || !strings.Contains(err.Error(), `"messages" has the name of another measure`) {
		t.Errorf("err = %v, want two measures named messages", err)
	}
	c = simple()
	c.Measures = append(c.Measures, experiment.ValueOf("n", func(experiment.Run) float64 { return 0 }))
	if _, err := c.Run(experiment.Options{}); err == nil || !strings.Contains(err.Error(), `"n" has the name of a parameter`) {
		t.Errorf("err = %v, want a measure named like the parameter n", err)
	}
	renamed := experiment.Messages()
	renamed.Name = "messages_again"
	c = simple()
	c.Measures = append(c.Measures, renamed)
	if _, err := c.Run(experiment.Options{Workers: 2}); err != nil {
		t.Errorf("renamed measure: %v", err)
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

// coin is an algorithm whose only effect is one random draw per node.
type coin struct{}

var coinOut = core.NewOutput[int]("coin", core.Once)

func (coin) OnStart(n *core.Node)               { coinOut.Emit(n, n.Rand().IntN(1<<30)) }
func (coin) OnMessage(*core.Node, core.Message) {}
func (coin) OnTick(*core.Node)                  {}

// coinCampaign measures the first node's draw in every run.
func coinCampaign(measures ...experiment.Measure) experiment.Campaign {
	if len(measures) == 0 {
		measures = []experiment.Measure{experiment.ValueOf("draw", func(r experiment.Run) float64 {
			return float64(coinOut.Last(r.Sim)[r.Nodes[0]])
		})}
	}
	return experiment.Campaign{
		Name: "coin", Seed: 3,
		Parameters: []experiment.Parameter{experiment.Ints("n", 2)},
		Build: func(s experiment.Scenario) core.SimConfig {
			nodes := core.Numbered("N", s.Int("n"))
			return core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: coin{}, MaxTime: 10}
		},
		Measures:     measures,
		Replications: experiment.Replications{Min: 5},
	}
}

// TestReplicasAreIndependent: replica r runs with Replication r, so the
// replicas of a scenario see different random choices.
func TestReplicasAreIndependent(t *testing.T) {
	c := coinCampaign()
	res, err := c.Run(experiment.Options{Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	draws := map[float64]bool{}
	for i, r := range res.Runs {
		if r.Replica != i || r.Replication != i || r.Seed != 3 {
			t.Errorf("run %d: replica %d, seed %d, replication %d", i, r.Replica, r.Seed, r.Replication)
		}
		draws[r.Obs["draw"].Value] = true
	}
	if len(draws) != len(res.Runs) {
		t.Errorf("%d runs, %d distinct draws: replicas repeat the same run", len(res.Runs), len(draws))
	}
}

// TestCampaignValidated: a campaign that cannot work is refused, with an
// error, before anything runs: a confidence outside (0, 1) (95 written for
// 0.95), sequential stopping without room for more replicas or with
// explicit seeds, two parameters with the same name, no scenario at all.
func TestCampaignValidated(t *testing.T) {
	cases := map[string]func(c *experiment.Campaign){
		"confidence 95":          func(c *experiment.Campaign) { c.Replications.Confidence = 95 },
		"confidence 1":           func(c *experiment.Campaign) { c.Replications.Confidence = 1 },
		"half-width without Max": func(c *experiment.Campaign) { c.Replications.HalfWidth = 0.1 },
		"half-width with seeds": func(c *experiment.Campaign) {
			c.Replications = experiment.Replications{Seeds: []int64{1, 2}, HalfWidth: 0.1, Max: 50}
		},
		"two parameters named n":     func(c *experiment.Campaign) { c.Parameters = append(c.Parameters, experiment.Ints("n", 3)) },
		"a parameter without values": func(c *experiment.Campaign) { c.Parameters = append(c.Parameters, experiment.Range("f", 3, 0)) },
		"a measure without a kind": func(c *experiment.Campaign) {
			c.Measures = append(c.Measures, experiment.Measure{Name: "latency", Eval: func(experiment.Run) experiment.Obs { return experiment.Obs{Value: 37} }})
		},
	}
	for name, spoil := range cases {
		c := coinCampaign()
		spoil(&c)
		done := make(chan error, 1)
		go func() { _, err := c.Run(experiment.Options{}); done <- err }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: accepted", name)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: Run did not return in 5 s", name)
		}
	}
}

// TestNaNObservation: a measure that observes something other than a
// number (NaN, an infinity) is an error naming the measure, and leaves no
// partial results behind.
func TestNaNObservation(t *testing.T) {
	c := coinCampaign(experiment.ValueOf("ratio", func(experiment.Run) float64 { return math.NaN() }))
	dir := t.TempDir()
	_, err := c.Run(experiment.Options{Out: dir})
	if err == nil || !strings.Contains(err.Error(), "ratio") {
		t.Errorf("err = %v, want an error naming the measure", err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "runs.jsonl")); err == nil && fi.Size() == 0 {
		t.Error("an empty runs.jsonl was left behind")
	}
}

// TestPanicInAMeasure: a panic in a measure (or in Build) becomes an error
// naming the scenario and the replica, instead of killing the process.
func TestPanicInAMeasure(t *testing.T) {
	c := coinCampaign(experiment.ValueOf("boom", func(r experiment.Run) float64 {
		if r.Replica == 2 {
			panic("boom")
		}
		return 1
	}))
	_, err := c.Run(experiment.Options{})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v, want the panic as an error", err)
	}
}

// TestTimeCensoring: a time measure whose event does not happen is censored
// at the horizon — the run was watched until then, even if it went quiet
// before — or, when a stop condition ended the run early, when it stopped.
func TestTimeCensoring(t *testing.T) {
	never := experiment.TimeOf("never", func(experiment.Run) (float64, bool) { return 0, false })
	for _, stop := range []bool{false, true} {
		c := coinCampaign(never)
		build := c.Build
		c.Build = func(s experiment.Scenario) core.SimConfig {
			cfg := build(s) // quiet after its start, horizon 10
			if stop {       // stops after the first instant (a mark keeps events pending)
				cfg.StopWhen = func(*core.Simulator) bool { return true }
				cfg.Marks = []core.Mark{{Time: 5, Label: "later"}}
			}
			return cfg
		}
		res, err := c.Run(experiment.Options{})
		if err != nil {
			t.Fatal(err)
		}
		want := 10.0
		if stop {
			want = 0
		}
		for _, r := range res.Runs {
			if o := r.Obs["never"]; !o.Censored || o.Value != want {
				t.Errorf("stop %v: observation %+v, want censored at %v (end %d, %q)", stop, o, want, r.End, r.EndReason)
			}
		}
	}
}

// TestSummaryCSV: summary.csv is valid CSV whatever the values of the
// parameters (commas, quotes), with as many fields in every row as in the
// header.
func TestSummaryCSV(t *testing.T) {
	c := coinCampaign()
	c.Parameters = append(c.Parameters, experiment.Strings("delay", "uniform(1,6)", `say "hi"`))
	res, err := c.Run(experiment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := res.WriteSummaryCSV(&buf); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1][1] != "uniform(1,6)" || rows[2][1] != `say "hi"` {
		t.Errorf("rows %q", rows)
	}
}
