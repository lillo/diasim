package experiment

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"

	"diasim/pkg/stats"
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

// Median of a Time (false if more than half of the runs are censored).
func (s Stat) Median() (float64, bool) { return s.Surv.Median() }

// Cell is a scenario with the aggregates of its measures.
type Cell struct {
	Scenario Scenario        // the scenario
	Runs     int             // runs of the scenario
	Stats    map[string]Stat // the aggregate of each measure, by name
}

// Finding is the result of an analysis on a group of scenarios.
type Finding struct {
	Analysis string             // the analysis: "threshold success at 0.50", "coverage safe", ...
	Group    string             // the parameters that identify the group: "algorithm=bracha n=31"
	Text     string             // the finding, readable
	Values   map[string]float64 // the numbers of the finding: "fstar", "theory", "gap", "coverage", "lo", "hi", "p", "pairs"
}

// Results are the runs and aggregates of a campaign.
type Results struct {
	Campaign *Campaign   // the declaration
	Runs     []RunRecord // every run, by scenario (in design order) and replica
	Cells    []Cell      // every scenario, in design order
	Findings []Finding   // the findings of the analyses, in declaration order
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
	for _, a := range c.Analyses {
		res.Findings = append(res.Findings, a.analyze(res)...)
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
	for name, write := range map[string]func(io.Writer) error{
		"runs.jsonl":    res.WriteRuns,
		"summary.csv":   res.WriteSummaryCSV,
		"summary.md":    res.WriteSummary,
		"campaign.json": res.WriteCampaign,
	} {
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
	head := append(c.parameterNames(), "runs")
	for _, m := range c.Measures {
		head = append(head, columns(m)...)
	}
	if _, err := fmt.Fprintln(w, strings.Join(head, ",")); err != nil {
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
		if _, err := fmt.Fprintln(w, strings.Join(row, ",")); err != nil {
			return err
		}
	}
	return nil
}

// WriteSummary writes a readable summary: a table of the scenarios and the
// findings of the analyses.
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
	if len(res.Findings) > 0 {
		fmt.Fprintf(w, "\n## Analyses\n\n")
		for _, f := range res.Findings {
			fmt.Fprintf(w, "- **%s** %s: %s\n", f.Analysis, f.Group, f.Text)
		}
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
		Analyses     []string     `json:"analyses"`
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
	for _, a := range c.Analyses {
		out.Analyses = append(out.Analyses, a.describe())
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

// ── Analyses ─────────────────────────────────────────────────────────────────

// Analysis is an analysis across the scenarios: Threshold,
// Coverage or Paired.
type Analysis interface {
	analyze(res *Results) []Finding
	describe() string
}

// groups splits the cells by every parameter except the given ones, in design
// order.
func (res *Results) groups(except ...string) (keys []string, groups map[string][]*Cell) {
	skip := map[string]bool{}
	for _, e := range except {
		skip[e] = true
	}
	var order []string
	for _, n := range res.Campaign.parameterNames() {
		if !skip[n] {
			order = append(order, n)
		}
	}
	groups = map[string][]*Cell{}
	for i := range res.Cells {
		k := res.Cells[i].Scenario.format(order)
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], &res.Cells[i])
	}
	return keys, groups
}

// Threshold finds the operational threshold f* of a parameter (Over): the
// largest value up to which a proportion holds with confidence — its Wilson
// lower bound is at least Level (default 0.95) at that value and at every
// lower one — and, with Theory, the gap f* - f_th from the theoretical
// threshold (a negative Theory means none for that group).
//
// The level says what f* means. At 0.95, "the property holds reliably": a
// single failure in a hundred runs, for instance a slow run cut by the
// horizon, lowers f*. At 0.5, "the property still holds in most runs": the
// point where it collapses, which is what a theoretical threshold predicts.
// A campaign may declare both.
type Threshold struct {
	Measure string               // a Proportion measure
	Over    string               // an integer parameter, usually the number of faulty nodes
	Level   float64              // the lower bound required (default 0.95)
	Theory  func(p Scenario) int // the theoretical threshold of a group (optional; negative: none)
}

func (t Threshold) describe() string {
	return fmt.Sprintf("threshold of %s over %s at %.2f", t.Measure, t.Over, t.level())
}

func (t Threshold) level() float64 {
	if t.Level == 0 {
		return 0.95
	}
	return t.Level
}

func (t Threshold) analyze(res *Results) []Finding {
	keys, groups := res.groups(t.Over)
	var out []Finding
	for _, k := range keys {
		cells := groups[k]
		sort.SliceStable(cells, func(i, j int) bool { return cells[i].Scenario.Int(t.Over) < cells[j].Scenario.Int(t.Over) })
		// Values where the measure does not apply (validity when the
		// broadcaster is the faulty one) say nothing either way: skipped.
		// Without any observation under faults there is no threshold.
		faulty := false
		for _, c := range cells {
			if c.Scenario.Int(t.Over) > 0 && c.Stats[t.Measure].N > 0 {
				faulty = true
			}
		}
		if !faulty {
			continue
		}
		fstar, found := 0, false
		for _, c := range cells {
			st := c.Stats[t.Measure]
			if st.N == 0 {
				continue
			}
			if st.Prop.Lo < t.level() {
				break
			}
			fstar, found = c.Scenario.Int(t.Over), true
		}
		f := Finding{Analysis: fmt.Sprintf("threshold %s at %.2f", t.Measure, t.level()), Group: k, Values: map[string]float64{}}
		if !found {
			first := cells[0]
			for _, c := range cells {
				if c.Stats[t.Measure].N > 0 {
					first = c
					break
				}
			}
			st := first.Stats[t.Measure]
			f.Text = fmt.Sprintf("%s* undefined: at %s=%d the lower bound of %s is %.3f < %.2f (%d/%d runs)",
				t.Over, t.Over, first.Scenario.Int(t.Over), t.Measure, st.Prop.Lo, t.level(), st.Prop.Successes, st.N)
			f.Values["fstar"] = -1
		} else {
			f.Text = fmt.Sprintf("%s* = %d", t.Over, fstar)
			f.Values["fstar"] = float64(fstar)
		}
		if t.Theory != nil && t.Theory(cells[0].Scenario) >= 0 {
			th := t.Theory(cells[0].Scenario)
			f.Values["theory"] = float64(th)
			if found {
				f.Values["gap"] = float64(fstar - th)
				f.Text += fmt.Sprintf(", theory %d, gap %+d", th, fstar-th)
			} else {
				f.Text += fmt.Sprintf(", theory %d", th)
			}
		}
		out = append(out, f)
	}
	return out
}

// Coverage is the fault coverage: the probability that a run with faults
// (Over > 0) still satisfies the measure, pooling every value above 0.
type Coverage struct {
	Measure string // a Proportion measure
	Over    string // an integer parameter; its values above 0 are the faulty ones
}

func (c Coverage) describe() string {
	return fmt.Sprintf("coverage of %s over %s > 0", c.Measure, c.Over)
}

func (c Coverage) analyze(res *Results) []Finding {
	keys, groups := res.groups(c.Over)
	conf := res.Campaign.Replications.confidence()
	var out []Finding
	for _, k := range keys {
		s, n := 0, 0
		for _, cell := range groups[k] {
			if cell.Scenario.Int(c.Over) > 0 {
				st := cell.Stats[c.Measure]
				s += st.Prop.Successes
				n += st.Prop.N
			}
		}
		if n == 0 {
			continue // the measure does not apply to the runs with faults
		}
		w := stats.Wilson(s, n, conf)
		out = append(out, Finding{Analysis: "coverage " + c.Measure, Group: k,
			Text:   fmt.Sprintf("%.3f [%.3f, %.3f] (%d/%d runs with faults)", w.P, w.Lo, w.Hi, s, n),
			Values: map[string]float64{"coverage": w.P, "lo": w.Lo, "hi": w.Hi}})
	}
	return out
}

// Paired compares two values A and B of a parameter on the same replicas: the
// replica r of A and of B see the same random choices. Proportions: McNemar
// on the discordant pairs; values and counts: Wilcoxon signed-rank on A-B.
type Paired struct {
	Measure   string // the measure compared
	Parameter string // the parameter whose values are compared
	A, B      any    // the two values
}

func (pc Paired) describe() string {
	return fmt.Sprintf("paired %v vs %v on %s", pc.A, pc.B, pc.Measure)
}

func (pc Paired) analyze(res *Results) []Finding {
	byPoint := map[string]map[int]RunRecord{}
	order := res.Campaign.parameterNames()
	for _, r := range res.Runs {
		k := r.Scenario.format(order)
		if byPoint[k] == nil {
			byPoint[k] = map[int]RunRecord{}
		}
		byPoint[k][r.Replica] = r
	}
	keys, groups := res.groups(pc.Parameter)
	var kind Kind
	for _, m := range res.Campaign.Measures {
		if m.Name == pc.Measure {
			kind = m.Kind
		}
	}
	var out []Finding
	for _, k := range keys {
		var pa, pb Scenario
		for _, c := range groups[k] {
			switch c.Scenario[pc.Parameter] {
			case pc.A:
				pa = c.Scenario
			case pc.B:
				pb = c.Scenario
			}
		}
		if pa == nil || pb == nil {
			continue
		}
		ra, rb := byPoint[pa.format(order)], byPoint[pb.format(order)]
		f := Finding{Analysis: fmt.Sprintf("paired %v vs %v %s", pc.A, pc.B, pc.Measure), Group: k, Values: map[string]float64{}}
		var diffs []float64
		onlyA, onlyB, pairs, aBetter, bBetter := 0, 0, 0, 0, 0
		for rep, a := range ra {
			b, ok := rb[rep]
			if !ok || a.Obs[pc.Measure].Missing || b.Obs[pc.Measure].Missing {
				continue
			}
			pairs++
			x, y := a.Obs[pc.Measure].Value, b.Obs[pc.Measure].Value
			diffs = append(diffs, x-y)
			if x > y {
				aBetter++
			} else if y > x {
				bBetter++
			}
			if kind == Proportion {
				if x == 1 && y == 0 {
					onlyA++
				} else if x == 0 && y == 1 {
					onlyB++
				}
			}
		}
		if kind == Proportion {
			p := stats.McNemar(onlyA, onlyB)
			f.Text = fmt.Sprintf("%d pairs: only %v holds in %d, only %v in %d; McNemar p = %.4g", pairs, pc.A, onlyA, pc.B, onlyB, p)
			f.Values["p"] = p
		} else {
			v, p := stats.Wilcoxon(diffs)
			f.Text = fmt.Sprintf("%d pairs: %v higher in %d, %v higher in %d; Wilcoxon V = %g, p = %.4g", pairs, pc.A, aBetter, pc.B, bBetter, v, p)
			f.Values["p"] = p
		}
		f.Values["pairs"] = float64(pairs)
		out = append(out, f)
	}
	return out
}
