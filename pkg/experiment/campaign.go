// Package experiment runs experiment campaigns that are declared, not
// programmed. A campaign says what varies (Parameters), how a run is built,
// what is measured on every run (Measures) and what is analysed across runs
// (Analyses); the package builds the design, runs every scenario with
// independent replications on all cores, aggregates each measure with the
// statistic that suits it and writes the results.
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
//		Analyses: []experiment.Analysis{
//			experiment.Threshold{Measure: "agreement", Over: "f", Level: 0.5,
//				Theory: func(s experiment.Scenario) int { return (s.Int("n") - 1) / 3 }},
//			experiment.Coverage{Measure: "agreement", Over: "f"},
//		},
//	}
//	res, err := c.Run(experiment.Options{Out: "results/my-broadcast"})
//	if err != nil {
//		log.Fatal(err)
//	}
//	res.Print(os.Stdout)
//	sim := c.One(experiment.Scenario{"n": 31, "f": 10}, 37) // reopen one run, with its trace
//
// To compare variants, the run can instead be composed from pieces whose
// alternatives are parameters: Network (nodes and topology), Algorithm (an
// Algorithms choice or an AlgorithmFunc), Faults (a Faultloads choice or a
// FaultFunc, see package faults) and Sim (delay model, engine, horizon);
// Tune then adjusts the configuration of a scenario.
//
// # Runs
//
// Runs execute in parallel, so everything with state — algorithm,
// adversary, delay model — is built anew for each run by a constructor and
// never shared. Every run must have a horizon (SimConfig.MaxTime): Run
// refuses a campaign without one, since unattended runs of an algorithm
// that never stops would never end.
//
// Replications vary core.SimConfig.Replication under the campaign's Seed,
// so the replica r of two scenarios sees the same random choices: comparisons
// between scenarios can be paired (Paired). Seeds instead runs one replica per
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
// # Analyses
//
//   - Threshold: the operational threshold f* of a parameter, with the gap
//     from a theoretical threshold. At Level 0.5 it is where the property
//     collapses, comparable with theory; at the default 0.95, up to where
//     it holds reliably (within the horizon). A campaign may declare both.
//   - Coverage: the probability that a run with faults still satisfies the
//     measure, pooling every value above 0.
//   - Paired: two values of a parameter on the same replicas — McNemar on the
//     discordant pairs of a proportion, Wilcoxon signed-rank otherwise.
//
// # Results
//
// With Options.Out, Run writes runs.jsonl (one record per run, with every
// observation), summary.csv (one row per scenario, every aggregate),
// summary.md (a readable table and the findings of the analyses) and
// campaign.json (the declaration and the code version). Reanalyze
// recomputes the summaries from runs.jsonl without running anything, with
// analyses added or changed; One reruns a single replica of a scenario with
// its full trace, for debugging.
package experiment

import (
	"fmt"
	"sort"
	"strings"

	"diasim/pkg/core"
	"diasim/pkg/faults"
	"diasim/pkg/topology"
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

// format renders the scenario in the given parameter order: "n=31 f=3".
func (p Scenario) format(order []string) string {
	var b strings.Builder
	for i, name := range order {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%s=%v", name, p[name])
	}
	return b.String()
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

// Opt is a named option of a Choice: a label and what it builds.
type Opt[T any] struct {
	// Label is the value of the choice in a Scenario.
	Label string
	// Build is the constructor the value selects.
	Build T
}

// Option names a constructor: Option("bracha", func(p Scenario) core.Algorithm {...}).
func Option[T any](label string, build T) Opt[T] { return Opt[T]{Label: label, Build: build} }

// Choice is a parameter whose values are named constructors: the scenario holds
// the label, Of returns the constructor.
type Choice[T any] struct {
	name   string
	labels []string
	builds map[string]T
}

// NewChoice declares a choice. Algorithms and Faultloads are the common ones.
func NewChoice[T any](name string, opts ...Opt[T]) *Choice[T] {
	c := &Choice[T]{name: name, builds: map[string]T{}}
	for _, o := range opts {
		if _, dup := c.builds[o.Label]; dup {
			panic(fmt.Sprintf("experiment: option %q twice in %q", o.Label, name))
		}
		c.labels = append(c.labels, o.Label)
		c.builds[o.Label] = o.Build
	}
	return c
}

// ParameterName is the name of the choice in a Scenario.
func (c *Choice[T]) ParameterName() string { return c.name }

// Values are the labels of the options, in declaration order.
func (c *Choice[T]) Values() []any {
	out := make([]any, len(c.labels))
	for i, l := range c.labels {
		out[i] = l
	}
	return out
}

// Of returns the constructor chosen at a scenario.
func (c *Choice[T]) Of(p Scenario) T { return c.builds[p.String(c.name)] }

// AlgorithmChoice is a parameter whose options build algorithms.
type AlgorithmChoice = Choice[func(Scenario) core.Algorithm]

// Algorithms declares a parameter whose options are algorithm constructors.
func Algorithms(name string, opts ...Opt[func(Scenario) core.Algorithm]) *AlgorithmChoice {
	return NewChoice(name, opts...)
}

// Algorithm builds the algorithm chosen at a scenario.
func (c *Choice[T]) Algorithm(p Scenario) core.Algorithm {
	return any(c.Of(p)).(func(Scenario) core.Algorithm)(p)
}

// FaultChoice is a parameter whose options build faultloads.
type FaultChoice = Choice[func(Scenario, faults.Net) faults.Faultload]

// Faultloads declares a parameter whose options are faultload constructors.
func Faultloads(name string, opts ...Opt[func(Scenario, faults.Net) faults.Faultload]) *FaultChoice {
	return NewChoice(name, opts...)
}

// Faults builds the faultload chosen at a scenario.
func (c *Choice[T]) Faults(p Scenario, net faults.Net) faults.Faultload {
	return any(c.Of(p)).(func(Scenario, faults.Net) faults.Faultload)(p, net)
}

// AlgorithmSource gives the algorithm of a run: an Algorithms choice, or
// AlgorithmFunc.
type AlgorithmSource interface {
	Algorithm(p Scenario) core.Algorithm
}

// AlgorithmFunc is a single algorithm constructor.
type AlgorithmFunc func(p Scenario) core.Algorithm

// Algorithm calls f.
func (f AlgorithmFunc) Algorithm(p Scenario) core.Algorithm { return f(p) }

// FaultSource gives the faultload of a run: a Faultloads choice, or
// FaultFunc.
type FaultSource interface {
	Faults(p Scenario, net faults.Net) faults.Faultload
}

// FaultFunc is a single faultload constructor.
type FaultFunc func(p Scenario, net faults.Net) faults.Faultload

// Faults calls f.
func (f FaultFunc) Faults(p Scenario, net faults.Net) faults.Faultload { return f(p, net) }

// ── The pieces of a run ──────────────────────────────────────────────────────

// Network says which nodes a run has and how they are connected.
type Network struct {
	// Size is the name of the parameter giving the number of nodes.
	Size string
	// N is the number of nodes when there is no Size parameter.
	N int
	// Prefix of the node IDs (default "N": N0, N1, ...).
	Prefix string
	// Topology connects the nodes (default FullMesh).
	Topology func(ids []core.NodeID) core.TopologyReader
}

// FullMesh connects every pair of nodes.
func FullMesh(ids []core.NodeID) core.TopologyReader { return topology.FullMesh(ids) }

// Ring connects the nodes in a ring.
func Ring(ids []core.NodeID) core.TopologyReader { return topology.Ring(ids) }

func (nw Network) ids(p Scenario) []core.NodeID {
	n := nw.N
	if nw.Size != "" {
		n = p.Int(nw.Size)
	}
	prefix := nw.Prefix
	if prefix == "" {
		prefix = "N"
	}
	return core.IDs(prefix, n)
}

// Sim holds the simulator settings of every run.
type Sim struct {
	// Delay builds the delay model of a run (default FixedDelay{1,1}). A
	// constructor, not a value: delay models may hold state.
	Delay func() core.DelayModel
	// Mode is the engine (default sequential).
	Mode core.ExecutionMode
	// MaxTime is the horizon of every run; a campaign must have one
	// (here, or set by Build).
	MaxTime int64
	// BatchSize is core.SimConfig.BatchSize.
	BatchSize int
}

// Replications says how many independent repetitions each scenario gets.
type Replications struct {
	// Seeds, if set, are the seeds of the replicas (one replica per seed,
	// Replication 0): to reproduce campaigns run with explicit seeds.
	// Otherwise every replica r runs with the campaign's Seed and
	// Replication r: the same replica of two scenarios sees the same random
	// choices, which makes paired comparisons valid.
	Seeds []int64
	// Min replicas per scenario (default 10); Max, with HalfWidth > 0, keeps
	// adding replicas to a scenario (in batches of Min) while some
	// proportion's Wilson interval is wider than ±HalfWidth.
	Min, Max int
	// HalfWidth is the half-width of the intervals that stops adding
	// replicas; 0 runs Min replicas per scenario.
	HalfWidth float64
	// Confidence of every interval (default 0.95).
	Confidence float64
}

// Seeds is the replication scheme with explicit seeds.
func Seeds(seeds ...int64) Replications { return Replications{Seeds: seeds} }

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
	// Seed identifies the scenario; replicas vary Replication.
	Seed int64
	// Parameters span the design: every combination of their values is a
	// scenario.
	Parameters []Parameter
	// Skip excludes scenarios (e.g. f > n).
	Skip func(p Scenario) bool

	// Network gives the nodes and the topology of a run (when Build is not
	// set).
	Network Network
	// Algorithm builds the algorithm of a run (required without Build).
	Algorithm AlgorithmSource
	// Faults builds the faultload of a run (optional).
	Faults FaultSource
	// Sim holds the simulator settings of every run.
	Sim Sim
	// Tune adjusts the configuration of a run, composed or built.
	Tune func(p Scenario, cfg *core.SimConfig)
	// Build, if set, replaces the composition: it returns the configuration
	// of the run (the runner sets the seed, the replication and the trace
	// destinations). It must return new algorithm and adversary instances
	// every time.
	Build func(p Scenario) core.SimConfig

	// Measures are observed on every run.
	Measures []Measure
	// Replications say how many runs each scenario gets.
	Replications Replications
	// Analyses are computed across the scenarios once the runs are done.
	Analyses []Analysis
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
	var cfg core.SimConfig
	if c.Build != nil {
		cfg = c.Build(p)
	} else {
		ids := c.Network.ids(p)
		topo := c.Network.Topology
		if topo == nil {
			topo = FullMesh
		}
		cfg = core.SimConfig{
			Nodes: ids, Topology: topo(ids),
			Mode: c.Sim.Mode, MaxTime: c.Sim.MaxTime, BatchSize: c.Sim.BatchSize,
		}
		if c.Algorithm == nil {
			panic("experiment: campaign " + c.Name + " has neither Build nor Algorithm")
		}
		cfg.Algorithm = c.Algorithm.Algorithm(p)
		if c.Sim.Delay != nil {
			cfg.Delay = c.Sim.Delay()
		}
		if c.Faults != nil {
			c.Faults.Faults(p, faults.Net{IDs: ids}).Apply(&cfg)
		}
	}
	if c.Tune != nil {
		c.Tune(p, &cfg)
	}
	if s := c.Replications.Seeds; len(s) > 0 {
		cfg.Seed, cfg.Replication = s[replica], 0
	} else {
		cfg.Seed, cfg.Replication = c.Seed, replica
	}
	return cfg
}
