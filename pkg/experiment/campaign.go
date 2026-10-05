// Package experiment runs experiment campaigns that are declared, not
// programmed. A campaign says what varies (Factors), how a run is built,
// what is measured on every run (Measures) and what is analysed across runs
// (Analyses); the package builds the design, runs every point with
// independent replications on all cores, aggregates each measure with the
// statistic that suits it and writes the results.
//
// # From a simulation to a campaign
//
// A campaign is built on top of a simulation that already works (core.New,
// Run). The simplest form passes that simulation as Build, a function of
// the point:
//
//	c := experiment.Campaign{
//		Name:    "my-broadcast",
//		Seed:    42,
//		Factors: []experiment.Factor{experiment.Ints("n", 7, 13, 31), experiment.Range("f", 0, 10)},
//		Skip:    func(p experiment.Point) bool { return p.Int("f") > p.Int("n")/3 },
//		Build: func(p experiment.Point) core.SimConfig {
//			cfg := scenario(p.Int("n"), p.Int("f")) // the simulation that already works
//			cfg.MaxTime = 500                        // every run needs a horizon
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
//				Theory: func(p experiment.Point) int { return (p.Int("n") - 1) / 3 }},
//			experiment.Coverage{Measure: "agreement", Over: "f"},
//		},
//	}
//	res, err := c.Run(experiment.Options{Out: "results/my-broadcast"})
//	if err != nil {
//		log.Fatal(err)
//	}
//	res.Print(os.Stdout)
//	sim := c.One(experiment.Point{"n": 31, "f": 10}, 37) // reopen one run, with its trace
//
// To compare variants, the run can instead be composed from pieces whose
// alternatives are factors: Network (nodes and topology), Algorithm (an
// Algorithms choice or an AlgorithmFunc), Faults (a Faultloads choice or a
// FaultFunc, see package faults) and Sim (delay model, engine, horizon);
// Tune then adjusts the configuration of a point.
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
// so the replica r of two points sees the same random choices: comparisons
// between points can be paired (Paired). Seeds instead runs one replica per
// explicit seed. With Max and HalfWidth, replicas are added to the points
// whose proportions are still too uncertain (sequential stopping). The
// results do not depend on the number of workers.
//
// # Measures and statistics
//
// A Measure observes one number per run and has a Kind, which decides its
// statistic across the replicas of a point:
//   - Proportion (ProportionOf, ProportionWhere): a probability with a
//     Wilson score interval;
//   - Value (ValueOf) and Count (CountOf, Steps, Messages): mean with a
//     Student t interval, median and upper quantiles;
//   - Time (TimeOf): the time of an event that some runs do not reach,
//     censored at the end of the run; Kaplan–Meier median and quantiles.
//
// A run where a measure does not apply (Obs.Missing) is left out of it;
// summaries show n/a for a point where it never applies. Package metrics
// holds the standard measures of broadcast and replication.
//
// # Analyses
//
//   - Threshold: the operational threshold f* of a factor, with the gap
//     from a theoretical threshold. At Level 0.5 it is where the property
//     collapses, comparable with theory; at the default 0.95, up to where
//     it holds reliably (within the horizon). A campaign may declare both.
//   - Coverage: the probability that a run with faults still satisfies the
//     measure, pooling every faulty level.
//   - Paired: two levels of a factor on the same replicas — McNemar on the
//     discordant pairs of a proportion, Wilcoxon signed-rank otherwise.
//
// # Results
//
// With Options.Out, Run writes runs.jsonl (one record per run, with every
// observation), summary.csv (one row per point, every aggregate),
// summary.md (a readable table and the findings of the analyses) and
// campaign.json (the declaration and the code version). Reanalyze
// recomputes the summaries from runs.jsonl without running anything, with
// analyses added or changed; One reruns a single replica of a point with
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

// ── Points and factors ───────────────────────────────────────────────────────

// Point is one point of the design: a value for every factor.
type Point map[string]any

// Int returns an integer factor.
func (p Point) Int(name string) int { return p.get(name).(int) }

// String returns a string factor (or the label of a choice).
func (p Point) String(name string) string { return p.get(name).(string) }

// Float returns a float factor.
func (p Point) Float(name string) float64 { return p.get(name).(float64) }

// Has reports whether the point has a factor.
func (p Point) Has(name string) bool { _, ok := p[name]; return ok }

func (p Point) get(name string) any {
	v, ok := p[name]
	if !ok {
		panic(fmt.Sprintf("experiment: the point has no factor %q (it has %v)", name, p.names()))
	}
	return v
}

func (p Point) names() []string {
	var ns []string
	for k := range p {
		ns = append(ns, k)
	}
	sort.Strings(ns)
	return ns
}

// format renders the point in the given factor order: "n=31 f=3".
func (p Point) format(order []string) string {
	var b strings.Builder
	for i, name := range order {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%s=%v", name, p[name])
	}
	return b.String()
}

// Factor is an independent variable of the campaign. The design is the
// cartesian product of the factors' levels, in the order the factors are
// declared (the last varies fastest).
type Factor interface {
	// FactorName is the name of the factor in a Point.
	FactorName() string
	// Levels are the values the factor takes.
	Levels() []any
}

type levels struct {
	name string
	vals []any
}

func (l levels) FactorName() string { return l.name }
func (l levels) Levels() []any      { return l.vals }

// Ints is a factor with integer levels.
func Ints(name string, vs ...int) Factor {
	l := levels{name: name}
	for _, v := range vs {
		l.vals = append(l.vals, v)
	}
	return l
}

// Range is an integer factor from from to to, both included.
func Range(name string, from, to int) Factor {
	l := levels{name: name}
	for v := from; v <= to; v++ {
		l.vals = append(l.vals, v)
	}
	return l
}

// Strings is a factor with string levels.
func Strings(name string, vs ...string) Factor {
	l := levels{name: name}
	for _, v := range vs {
		l.vals = append(l.vals, v)
	}
	return l
}

// Floats is a factor with float levels.
func Floats(name string, vs ...float64) Factor {
	l := levels{name: name}
	for _, v := range vs {
		l.vals = append(l.vals, v)
	}
	return l
}

// Opt is a named option of a Choice: a label and what it builds.
type Opt[T any] struct {
	// Label is the level of the choice in a Point.
	Label string
	// Build is the constructor the level selects.
	Build T
}

// Option names a constructor: Option("bracha", func(p Point) core.Algorithm {...}).
func Option[T any](label string, build T) Opt[T] { return Opt[T]{Label: label, Build: build} }

// Choice is a factor whose levels are named constructors: the point holds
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

// FactorName is the name of the choice in a Point.
func (c *Choice[T]) FactorName() string { return c.name }

// Levels are the labels of the options, in declaration order.
func (c *Choice[T]) Levels() []any {
	out := make([]any, len(c.labels))
	for i, l := range c.labels {
		out[i] = l
	}
	return out
}

// Of returns the constructor chosen at a point.
func (c *Choice[T]) Of(p Point) T { return c.builds[p.String(c.name)] }

// AlgorithmChoice is a factor whose options build algorithms.
type AlgorithmChoice = Choice[func(Point) core.Algorithm]

// Algorithms declares a factor whose options are algorithm constructors.
func Algorithms(name string, opts ...Opt[func(Point) core.Algorithm]) *AlgorithmChoice {
	return NewChoice(name, opts...)
}

// Algorithm builds the algorithm chosen at a point.
func (c *Choice[T]) Algorithm(p Point) core.Algorithm {
	return any(c.Of(p)).(func(Point) core.Algorithm)(p)
}

// FaultChoice is a factor whose options build faultloads.
type FaultChoice = Choice[func(Point, faults.Net) faults.Faultload]

// Faultloads declares a factor whose options are faultload constructors.
func Faultloads(name string, opts ...Opt[func(Point, faults.Net) faults.Faultload]) *FaultChoice {
	return NewChoice(name, opts...)
}

// Faults builds the faultload chosen at a point.
func (c *Choice[T]) Faults(p Point, net faults.Net) faults.Faultload {
	return any(c.Of(p)).(func(Point, faults.Net) faults.Faultload)(p, net)
}

// AlgorithmSource gives the algorithm of a run: an Algorithms choice, or
// AlgorithmFunc.
type AlgorithmSource interface{ Algorithm(p Point) core.Algorithm }

// AlgorithmFunc is a single algorithm constructor.
type AlgorithmFunc func(p Point) core.Algorithm

// Algorithm calls f.
func (f AlgorithmFunc) Algorithm(p Point) core.Algorithm { return f(p) }

// FaultSource gives the faultload of a run: a Faultloads choice, or
// FaultFunc.
type FaultSource interface {
	Faults(p Point, net faults.Net) faults.Faultload
}

// FaultFunc is a single faultload constructor.
type FaultFunc func(p Point, net faults.Net) faults.Faultload

// Faults calls f.
func (f FaultFunc) Faults(p Point, net faults.Net) faults.Faultload { return f(p, net) }

// ── The pieces of a run ──────────────────────────────────────────────────────

// Network says which nodes a run has and how they are connected.
type Network struct {
	// Size is the name of the factor giving the number of nodes.
	Size string
	// N is the number of nodes when there is no Size factor.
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

func (nw Network) ids(p Point) []core.NodeID {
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

// Replications says how many independent repetitions each point gets.
type Replications struct {
	// Seeds, if set, are the seeds of the replicas (one replica per seed,
	// Replication 0): to reproduce campaigns run with explicit seeds.
	// Otherwise every replica r runs with the campaign's Seed and
	// Replication r: the same replica of two points sees the same random
	// choices, which makes paired comparisons valid.
	Seeds []int64
	// Min replicas per point (default 10); Max, with HalfWidth > 0, keeps
	// adding replicas to a point (in batches of Min) while some
	// proportion's Wilson interval is wider than ±HalfWidth.
	Min, Max int
	// HalfWidth is the half-width of the intervals that stops adding
	// replicas; 0 runs Min replicas per point.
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
	// Factors span the design: every combination of their levels is a
	// point.
	Factors []Factor
	// Skip excludes points of the design (e.g. f > n).
	Skip func(p Point) bool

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
	Tune func(p Point, cfg *core.SimConfig)
	// Build, if set, replaces the composition: it returns the configuration
	// of the run (the runner sets the seed, the replication and the trace
	// destinations). It must return new algorithm and adversary instances
	// every time.
	Build func(p Point) core.SimConfig

	// Measures are observed on every run.
	Measures []Measure
	// Replications say how many runs each point gets.
	Replications Replications
	// Analyses are computed across the points once the runs are done.
	Analyses []Analysis
}

// points enumerates the design in factor order (the last factor varies
// fastest).
func (c *Campaign) points() []Point {
	pts := []Point{{}}
	for _, f := range c.Factors {
		var next []Point
		for _, p := range pts {
			for _, v := range f.Levels() {
				q := Point{}
				for k, x := range p {
					q[k] = x
				}
				q[f.FactorName()] = v
				next = append(next, q)
			}
		}
		pts = next
	}
	var out []Point
	for _, p := range pts {
		if c.Skip == nil || !c.Skip(p) {
			out = append(out, p)
		}
	}
	return out
}

func (c *Campaign) factorNames() []string {
	var ns []string
	for _, f := range c.Factors {
		ns = append(ns, f.FactorName())
	}
	return ns
}

// config builds the configuration of one run.
func (c *Campaign) config(p Point, replica int) core.SimConfig {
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
