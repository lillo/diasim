package experiment

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/lillo/diasim/pkg/stats"
)

// Stat is the aggregate of one measure over the replicas of a scenario.
type Stat struct {
	Measure string           // the name of the measure
	Kind    Kind             // the kind of the measure, which says which field is set
	N       int              // runs where the measure applies
	Prop    stats.Proportion // Proportion
	Sum     stats.Summary    // Value, Count
	Surv    stats.Survival   // Time
}

// Median of a Time: the first time at which the Kaplan-Meier estimate of
// the runs still waiting for the event falls to one half (false if it never
// does by the end of the observations).
func (s Stat) Median() (float64, bool) { return s.Surv.Median() }

// Cell is a scenario with the aggregates of its measures.
type Cell struct {
	Scenario Scenario        // the scenario
	Runs     int             // runs of the scenario
	Stats    map[string]Stat // the aggregate of each measure, by name
}

// Results are the runs and aggregates of a campaign.
type Results struct {
	Campaign *Campaign   // the declaration
	Runs     []RunRecord // every run, by scenario (in design order) and replica
	Cells    []Cell      // every scenario, in design order
}

func newResults(c *Campaign, pts []Scenario, runs []RunRecord) *Results {
	res := &Results{Campaign: c, Runs: runs}
	conf := c.Replications.confidence()
	byPoint := make([][]RunRecord, len(pts))
	for _, r := range runs {
		byPoint[r.index] = append(byPoint[r.index], r)
	}
	for i, p := range pts {
		cell := Cell{Scenario: p, Runs: len(byPoint[i]), Stats: map[string]Stat{}}
		for _, m := range c.Measures {
			cell.Stats[m.Name] = aggregate(m, byPoint[i], conf)
		}
		res.Cells = append(res.Cells, cell)
	}
	return res
}

func aggregate(m Measure, runs []RunRecord, conf float64) Stat {
	st := Stat{Measure: m.Name, Kind: m.Kind}
	var xs []float64
	var obs []bool
	succ := 0
	for _, r := range runs {
		o := r.Obs[m.Name]
		if o.Missing {
			continue
		}
		st.N++
		xs = append(xs, o.Value)
		obs = append(obs, !o.Censored)
		if o.Value == 1 {
			succ++
		}
	}
	switch m.Kind {
	case Proportion:
		st.Prop = stats.Wilson(succ, st.N, conf)
	case Value, Count:
		st.Sum = stats.Describe(xs, conf)
	case Time:
		st.Surv = stats.KaplanMeier(xs, obs, conf)
	}
	return st
}

// Cell returns the cell of a scenario (nil if the scenario is not in the design).
func (res *Results) Cell(p Scenario) *Cell {
	for i := range res.Cells {
		if sameScenario(res.Cells[i].Scenario, p) {
			return &res.Cells[i]
		}
	}
	return nil
}

func sameScenario(a, b Scenario) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// ── Output ───────────────────────────────────────────────────────────────────

func (res *Results) writeAll(dir string) error {
	for _, out := range []struct {
		name  string
		write func(io.Writer) error
	}{
		{"campaign.json", res.WriteCampaign},
		{"runs.jsonl", res.WriteRuns},
		{"summary.csv", res.WriteSummaryCSV},
		{"summary.md", res.WriteSummary},
	} {
		name, write := out.name, out.write
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if err := write(f); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
}

// WriteRuns writes one JSON record per run.
func (res *Results) WriteRuns(w io.Writer) error {
	enc := json.NewEncoder(w)
	for _, r := range res.Runs {
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	return nil
}

// columns of a measure in the summary.
func columns(m Measure) []string {
	switch m.Kind {
	case Proportion:
		return []string{m.Name, m.Name + "_lo", m.Name + "_hi", m.Name + "_n"}
	case Time:
		return []string{m.Name + "_median", m.Name + "_events", m.Name + "_n"}
	}
	return []string{m.Name + "_mean", m.Name + "_lo", m.Name + "_hi", m.Name + "_median", m.Name + "_q95"}
}

func (st Stat) cells() []string {
	f := func(x float64) string { return fmt.Sprintf("%.4f", x) }
	if st.N == 0 { // the measure does not apply to the scenario
		blank := make([]string, len(columns(Measure{Kind: st.Kind})))
		if st.Kind != Value && st.Kind != Count {
			blank[len(blank)-1] = "0"
		}
		return blank
	}
	switch st.Kind {
	case Proportion:
		return []string{f(st.Prop.P), f(st.Prop.Lo), f(st.Prop.Hi), fmt.Sprint(st.N)}
	case Time:
		med := "censored"
		if m, ok := st.Median(); ok {
			med = fmt.Sprint(m)
		}
		return []string{med, fmt.Sprint(st.Surv.Events), fmt.Sprint(st.N)}
	}
	return []string{f(st.Sum.Mean), f(st.Sum.MeanLo), f(st.Sum.MeanHi), f(st.Sum.Median), f(st.Sum.Q95)}
}

// WriteSummaryCSV writes one row per scenario with every aggregate.
func (res *Results) WriteSummaryCSV(w io.Writer) error {
	c := res.Campaign
	cw := csv.NewWriter(w)
	head := append(c.parameterNames(), "runs")
	for _, m := range c.Measures {
		head = append(head, columns(m)...)
	}
	if err := cw.Write(head); err != nil {
		return err
	}
	for _, cell := range res.Cells {
		row := []string{}
		for _, n := range c.parameterNames() {
			row = append(row, fmt.Sprint(cell.Scenario[n]))
		}
		row = append(row, fmt.Sprint(cell.Runs))
		for _, m := range c.Measures {
			row = append(row, cell.Stats[m.Name].cells()...)
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteSummary writes a readable summary: a table of the scenarios, one
// column per measure.
func (res *Results) WriteSummary(w io.Writer) error {
	c := res.Campaign
	fmt.Fprintf(w, "# %s\n\n%d scenarios, %d runs, confidence %.0f%%\n\n", c.Name, len(res.Cells), len(res.Runs), 100*c.Replications.confidence())
	head := append(c.parameterNames(), "runs")
	for _, m := range c.Measures {
		head = append(head, m.Name)
	}
	fmt.Fprintf(w, "| %s |\n|%s\n", strings.Join(head, " | "), strings.Repeat("---|", len(head)))
	for _, cell := range res.Cells {
		row := []string{}
		for _, n := range c.parameterNames() {
			row = append(row, fmt.Sprint(cell.Scenario[n]))
		}
		row = append(row, fmt.Sprint(cell.Runs))
		for _, m := range c.Measures {
			row = append(row, cell.Stats[m.Name].short())
		}
		fmt.Fprintf(w, "| %s |\n", strings.Join(row, " | "))
	}
	return nil
}

// Print writes the summary.
func (res *Results) Print(w io.Writer) { res.WriteSummary(w) }

func (st Stat) short() string {
	if st.N == 0 {
		return "n/a" // the measure does not apply to the scenario
	}
	switch st.Kind {
	case Proportion:
		return fmt.Sprintf("%.2f [%.2f, %.2f]", st.Prop.P, st.Prop.Lo, st.Prop.Hi)
	case Time:
		if m, ok := st.Median(); ok {
			return fmt.Sprintf("median %g (%d/%d)", m, st.Surv.Events, st.N)
		}
		return fmt.Sprintf("censored (%d/%d)", st.Surv.Events, st.N)
	}
	return fmt.Sprintf("%.4g ± %.2g", st.Sum.Mean, (st.Sum.MeanHi-st.Sum.MeanLo)/2)
}

// WriteCampaign writes the declaration of the campaign and the version of
// the code: with runs.jsonl, what is needed to reproduce it.
func (res *Results) WriteCampaign(w io.Writer) error {
	c := res.Campaign
	type parameter struct {
		Name   string `json:"name"`
		Values []any  `json:"values"`
	}
	type measure struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	out := struct {
		Name         string       `json:"name"`
		Seed         int64        `json:"seed"`
		Parameters   []parameter  `json:"parameters"`
		Measures     []measure    `json:"measures"`
		Replications Replications `json:"replications"`
		Scenarios    int          `json:"scenarios"`
		Runs         int          `json:"runs"`
		Commit       string       `json:"commit,omitempty"`
		GoVersion    string       `json:"go_version,omitempty"`
	}{Name: c.Name, Seed: c.Seed, Replications: c.Replications, Scenarios: len(res.Cells), Runs: len(res.Runs)}
	for _, f := range c.Parameters {
		out.Parameters = append(out.Parameters, parameter{f.ParameterName(), f.Values()})
	}
	for _, m := range c.Measures {
		out.Measures = append(out.Measures, measure{m.Name, m.Kind.String()})
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		out.GoVersion = info.GoVersion
		for _, kv := range info.Settings {
			if kv.Key == "vcs.revision" {
				out.Commit = kv.Value
			}
		}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
