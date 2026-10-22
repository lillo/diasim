// Package experiment runs experiment campaigns that are declared, not
// programmed. A campaign says what varies (Parameters), how a run is built
// and what is measured on every run (Measures); the package builds the
// design, runs every scenario with independent replications on all cores,
// summarises each measure with the statistic that suits it and writes the
// runs to disk, for the analysis.
//
// # From a simulation to a campaign
//
// A campaign is built on top of a simulation that already works (core.New,
// Run). The simplest form passes that simulation as Build, a function of
// the scenario:
//
//	c := experiment.Campaign{
//		Name:       "my-broadcast",
//		Seed:       42,
//		Parameters: []experiment.Parameter{experiment.Ints("n", 7, 13, 31), experiment.Range("f", 0, 10)},
//		Skip:       func(s experiment.Scenario) bool { return s.Int("f") > s.Int("n")/3 },
//		Build: func(s experiment.Scenario) core.SimConfig {
//			cfg := simulation(s.Int("n"), s.Int("f")) // the simulation that already works
//			cfg.MaxTime = 500                          // every run needs a horizon
//			return cfg
//		},
//		Measures: []experiment.Measure{
//			metrics.AgreementOf(), // proportion -> Wilson interval
//			metrics.Latency(0.95), // time, censored -> Kaplan–Meier
//			experiment.Messages(), // count -> mean with a t interval
//		},
//		Replications: experiment.Replications{Min: 100, Max: 1000, HalfWidth: 0.05},
//	}
//	res, err := c.Run(experiment.Options{Out: "results/my-broadcast"})
//	if err != nil {
//		log.Fatal(err)
//	}
//	res.Print(os.Stdout)
//	sim := c.One(experiment.Scenario{"n": 31, "f": 10}, 37) // reopen one run, with its trace
//
// To compare variants, make them parameters and read their values in
// Build: a string parameter selects with a switch, a numeric one goes into
// a field of the configuration.
//
// # Runs
//
// Runs execute in parallel, so everything with state — algorithm,
// adversary, delay model — is built anew for each run by Build and never
// shared. Every run must have a horizon (SimConfig.MaxTime): Run
// refuses a campaign without one, since unattended runs of an algorithm
// that never stops would never end.
//
// Replications vary core.SimConfig.Replication under the campaign's Seed,
// so the replica r of two scenarios sees the same random choices: comparisons
// between scenarios can be paired, replica by replica. Seeds instead runs one replica per
// explicit seed. With Max and HalfWidth, replicas are added to the scenarios
// whose proportions are still too uncertain (sequential stopping). The
// results do not depend on the number of workers.
//
// # Measures and statistics
//
// A Measure observes one number per run and has a Kind, which decides its
// statistic across the replicas of a scenario:
//   - Proportion (ProportionOf, ProportionWhere): a probability with a
//     Wilson score interval;
//   - Value (ValueOf) and Count (CountOf, Steps, Messages): mean with a
//     Student t interval, median and upper quantiles;
//   - Time (TimeOf): the time of an event that some runs do not reach,
//     censored at the end of the run; Kaplan–Meier median and quantiles.
//
// A run where a measure does not apply (Obs.Missing) is left out of it;
// summaries show n/a for a scenario where it never applies. Package metrics
// holds the standard measures of broadcast and replication.
//
// # Results
//
// With Options.Out, Run writes runs.jsonl (one JSON record per run, with
// every observation), summary.csv (one row per scenario, every aggregate),
// summary.md (the table that Print shows) and campaign.json (the
// declaration and the code version). The analysis of a campaign —
// thresholds, coverage, paired comparisons, plots — is done on runs.jsonl
// with standard statistical tools; the Python package pydiasim, in the
// repository, reads it into a pandas DataFrame and has helpers for the
// common analyses. One reruns a single replica of a scenario with its full
// trace, for debugging.
package experiment

import (
	"fmt"
	"sort"

	"github.com/lillo/diasim/pkg/core"
)

// ── Points and parameters ───────────────────────────────────────────────────────

// Scenario is a combination of values, one for every parameter of the
// campaign: "algorithm=bracha n=31 f=3". The campaign runs every scenario
// with its replications. (In design of experiments: parameters, values and
// scenarios are factors, levels and design points.)
type Scenario map[string]any

// Int returns an integer parameter.
func (p Scenario) Int(name string) int { return p.get(name).(int) }

// String returns a string parameter (or the label of a choice).
func (p Scenario) String(name string) string { return p.get(name).(string) }

// Float returns a float parameter.
func (p Scenario) Float(name string) float64 { return p.get(name).(float64) }

// Has reports whether the scenario has a parameter.
func (p Scenario) Has(name string) bool { _, ok := p[name]; return ok }

func (p Scenario) get(name string) any {
	v, ok := p[name]
	if !ok {
		panic(fmt.Sprintf("experiment: the scenario has no parameter %q (it has %v)", name, p.names()))
	}
	return v
}

func (p Scenario) names() []string {
	var ns []string
	for k := range p {
		ns = append(ns, k)
	}
	sort.Strings(ns)
	return ns
}

// Parameter is an independent variable of the campaign. The design is the
// cartesian product of the parameters' values, in the order the parameters are
// declared (the last varies fastest).
type Parameter interface {
	// ParameterName is the name of the parameter in a Scenario.
	ParameterName() string
	// Values are the values the parameter takes.
	Values() []any
}

type paramValues struct {
	name string
	vals []any
}

func (l paramValues) ParameterName() string { return l.name }
func (l paramValues) Values() []any         { return l.vals }

// Ints is a parameter with integer values.
func Ints(name string, vs ...int) Parameter {
	l := paramValues{name: name}
	for _, v := range vs {
		l.vals = append(l.vals, v)
	}
	return l
}

// Range is an integer parameter from from to to, both included.
func Range(name string, from, to int) Parameter {
	l := paramValues{name: name}
	for v := from; v <= to; v++ {
		l.vals = append(l.vals, v)
	}
	return l
}

// Strings is a parameter with string values.
func Strings(name string, vs ...string) Parameter {
	l := paramValues{name: name}
	for _, v := range vs {
		l.vals = append(l.vals, v)
	}
	return l
}

// Floats is a parameter with float values.
func Floats(name string, vs ...float64) Parameter {
	l := paramValues{name: name}
	for _, v := range vs {
		l.vals = append(l.vals, v)
	}
	return l
}

// Replications says how many independent repetitions each scenario gets.
type Replications struct {
	// Seeds, if set, are the seeds of the replicas (one replica per seed,
	// Replication 0): to reproduce campaigns run with explicit seeds.
	// Otherwise every replica r runs with the campaign's Seed and
	// Replication r: the same replica of two scenarios sees the same random
	// choices, which makes paired comparisons valid.
	Seeds []int64 `json:"seeds,omitempty"`
	// Min replicas per scenario (default 10).
	Min int `json:"min"`
	// Max, with HalfWidth > 0, keeps adding replicas to a scenario (in
	// batches of Min) while some proportion's Wilson interval is wider than
	// ±HalfWidth, up to Max replicas.
	Max int `json:"max,omitempty"`
	// HalfWidth is the half-width of the intervals that stops adding
	// replicas; 0 runs Min replicas per scenario.
	HalfWidth float64 `json:"half_width,omitempty"`
	// Confidence of every interval (default 0.95).
	Confidence float64 `json:"confidence,omitempty"`
}

// Seeds is the replication scheme with explicit seeds.
func Seeds(seeds ...int64) Replications { return Replications{Seeds: seeds} }

// check reports a replication scheme that cannot work: a confidence
// outside (0, 1) (0.95, not 95), or sequential stopping (HalfWidth) without
// room to add replicas or with explicit seeds.
func (r Replications) check() error {
	first := r.Min
	if first <= 0 {
		first = 10
	}
	switch {
	case r.Confidence != 0 && !(r.Confidence > 0 && r.Confidence < 1):
		return fmt.Errorf("confidence %v is not in (0, 1): write 0.95 for 95%%", r.Confidence)
	case r.HalfWidth < 0:
		return fmt.Errorf("negative half-width %v", r.HalfWidth)
	case r.HalfWidth > 0 && len(r.Seeds) > 0:
		return fmt.Errorf("sequential stopping (HalfWidth) adds replications: it cannot be used with explicit Seeds")
	case r.HalfWidth > 0 && r.Max <= first:
		return fmt.Errorf("sequential stopping (HalfWidth) needs Max above Min (Max %d, Min %d)", r.Max, first)
	}
	return nil
}

func (r Replications) confidence() float64 {
	if r.Confidence == 0 {
		return 0.95
	}
	return r.Confidence
}

// Campaign is the declaration of an experiment campaign.
type Campaign struct {
	// Name of the campaign, in its results.
	Name string
	// Seed is the seed of every run; the replications vary Replication.
	Seed int64
	// Parameters span the design: every combination of their values is a
	// scenario.
	Parameters []Parameter
	// Skip excludes scenarios (e.g. f > n).
	Skip func(p Scenario) bool

	// Build returns the configuration of a run of a scenario (required).
	// It is called once for every run, and once more per scenario before
	// the runs, to validate its configuration. It must return new values of
	// everything with state — algorithm, adversary, delay model — every
	// time, and must not modify the scenario, since the runs execute in
	// parallel. The runner sets the seed, the replication and the trace
	// destinations.
	Build func(s Scenario) core.SimConfig

	// Measures are observed on every run.
	Measures []Measure
	// Replications say how many runs each scenario gets.
	Replications Replications
}

// scenarios enumerates the design in parameter order (the last parameter varies
// fastest).
func (c *Campaign) scenarios() []Scenario {
	pts := []Scenario{{}}
	for _, f := range c.Parameters {
		var next []Scenario
		for _, p := range pts {
			for _, v := range f.Values() {
				q := Scenario{}
				for k, x := range p {
					q[k] = x
				}
				q[f.ParameterName()] = v
				next = append(next, q)
			}
		}
		pts = next
	}
	var out []Scenario
	for _, p := range pts {
		if c.Skip == nil || !c.Skip(p) {
			out = append(out, p)
		}
	}
	return out
}

func (c *Campaign) parameterNames() []string {
	var ns []string
	for _, f := range c.Parameters {
		ns = append(ns, f.ParameterName())
	}
	return ns
}

// config builds the configuration of one run.
func (c *Campaign) config(p Scenario, replica int) core.SimConfig {
	if c.Build == nil {
		panic("experiment: campaign " + c.Name + " has no Build")
	}
	cfg := c.Build(p)
	if s := c.Replications.Seeds; len(s) > 0 {
		cfg.Seed, cfg.Replication = s[replica], 0
	} else {
		cfg.Seed, cfg.Replication = c.Seed, replica
	}
	return cfg
}
