// Package experiment runs experiment campaigns declared, not programmed:
// the student says what varies (factors), how a run is built (network,
// algorithm, faults, simulator settings), what is measured on every run
// (measures) and what is analysed across runs (analyses); the package builds
// the design, runs every point with independent replications on all cores,
// aggregates each measure with the right statistic and writes the results.
//
// A campaign is built on top of a simulation that already works: the
// simplest form passes that simulation as Build. The parts (Network,
// Algorithm, Faults, Sim) are for campaigns that compare variants. Either
// way the runner builds the simulator of each run — the student never
// shares a simulator, an algorithm or an adversary between runs — and
// c.One(point, replica) reopens any run, with its full trace, for
// debugging.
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
// cartesian product of the factors' levels.
type Factor interface {
	FactorName() string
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
	Label string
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

func (c *Choice[T]) FactorName() string { return c.name }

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

func (f AlgorithmFunc) Algorithm(p Point) core.Algorithm { return f(p) }

// FaultSource gives the faultload of a run: a Faultloads choice, or
// FaultFunc.
type FaultSource interface {
	Faults(p Point, net faults.Net) faults.Faultload
}

// FaultFunc is a single faultload constructor.
type FaultFunc func(p Point, net faults.Net) faults.Faultload

func (f FaultFunc) Faults(p Point, net faults.Net) faults.Faultload { return f(p, net) }

// ── The pieces of a run ──────────────────────────────────────────────────────

// Network says which nodes a run has and how they are connected.
type Network struct {
	// Size is the name of the factor giving the number of nodes; N is used
	// when there is no such factor.
	Size string
	N    int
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
	Mode  core.ExecutionMode
	// MaxTime is the horizon of every run; a campaign must have one
	// (here, or set by Build).
	MaxTime   int64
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
	// Min replicas per point; Max, with HalfWidth > 0, keeps adding
	// replicas to a point (in batches of Min) while some proportion's
	// Wilson interval is wider than ±HalfWidth.
	Min, Max  int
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
	Name string
	// Seed identifies the scenario; replicas vary Replication.
	Seed    int64
	Factors []Factor
	// Skip excludes points of the design (e.g. f > n).
	Skip func(p Point) bool

	// The pieces of a run, which the runner composes...
	Network   Network
	Algorithm AlgorithmSource
	Faults    FaultSource
	Sim       Sim
	// ...then lets Tune adjust.
	Tune func(p Point, cfg *core.SimConfig)
	// Build, if set, replaces the composition: it returns the configuration
	// of the run (the runner sets the seed, the replication and the trace
	// destinations). It must return new algorithm and adversary instances
	// every time.
	Build func(p Point) core.SimConfig

	Measures     []Measure
	Replications Replications
	Analyses     []Analysis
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
