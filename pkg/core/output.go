package core

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"sync"
)

// Semantics says how the simulator treats the values of an output.
type Semantics uint8

const (
	// Current: the value the node holds now; it may change at any time
	// (the leader it recognises, its parent in a tree, an estimate).
	Current Semantics = iota
	// Once: at most one value per instance (a delivery, a decision); a
	// second emission is recorded as a VIOLATION.
	Once
	// Sequence: the i-th value is position i of a sequence (the entries a
	// node commits).
	Sequence
)

// String returns current, once or sequence.
func (s Semantics) String() string {
	switch s {
	case Once:
		return "once"
	case Sequence:
		return "sequence"
	}
	return "current"
}

// Output is an observable fact a node declares — a delivery, a decision,
// the leader it recognises — declared once, with the type of its values
// and its semantics:
//
//	var leader = core.NewOutput[core.NodeID]("leader", core.Current)
//
//	leader.Emit(n, id)       // in a handler
//	leader.Last(sim)         // in an oracle: the last value of every node
//
// Specifications and metrics are written on outputs, not on a node's
// private state. The core knows only the semantics; the vocabulary shared
// by the examples, the bootcamps and the metrics (Deliver, Decide, Commit,
// Leader, ...) is in package outputs. Unlike variables and timers, outputs
// are identified by name, since the name is what specifications and
// metrics read: two declarations with the same name are the same output,
// and must agree on the type of the values and the semantics (a second
// declaration that does not panics).
type Output[T any] struct {
	name string
	sem  Semantics
}

// NewOutput declares an output.
func NewOutput[T any](name string, sem Semantics) Output[T] {
	if name == "" {
		panic("core.NewOutput: empty name")
	}
	declared.Lock()
	defer declared.Unlock()
	d := outputDecl{reflect.TypeFor[T](), sem}
	if prev, ok := declared.m[name]; ok && prev != d {
		panic(fmt.Sprintf("core.NewOutput: output %q declared with values of type %v and semantics %v, and before with %v and %v",
			name, d.typ, d.sem, prev.typ, prev.sem))
	}
	if declared.m == nil {
		declared.m = map[string]outputDecl{}
	}
	declared.m[name] = d
	return Output[T]{name: name, sem: sem}
}

// declared holds, by name, the type and semantics of the outputs declared.
var declared struct {
	sync.Mutex
	m map[string]outputDecl
}

type outputDecl struct {
	typ reflect.Type
	sem Semantics
}

// Name returns the name of the output.
func (o Output[T]) Name() string { return o.name }

// Semantics returns the semantics of the output.
func (o Output[T]) Semantics() Semantics { return o.sem }

// Emit declares a value of the output. It is recorded in the trace when the
// handler returns (a node that crashes in between produces nothing).
func (o Output[T]) Emit(n *Node, v T) { o.EmitFor(n, "", v) }

// EmitFor declares a value for one instance of the algorithm (the broadcast
// of one sender, the consensus of one slot); Once applies per instance.
func (o Output[T]) EmitFor(n *Node, instance string, v T) {
	n.runtime.AddAction(Action{typ: ActionOutput, payload: v, outName: o.name, outSem: o.sem, instance: instance})
}

// Last returns, for every node that emitted the output (single instance),
// the last value it emitted.
func (o Output[T]) Last(s *Simulator) map[NodeID]T { return o.LastFor(s, "") }

// LastFor is Last for one instance.
func (o Output[T]) LastFor(s *Simulator, instance string) map[NodeID]T {
	out := make(map[NodeID]T)
	for _, n := range s.nodes[1:] {
		for _, e := range n.emissions {
			if e.Name == o.name && e.Instance == instance {
				if v, ok := e.Value.(T); ok {
					out[n.id] = v
				}
			}
		}
	}
	return out
}

// Values returns the values node id emitted (single instance), in order:
// for a Sequence, the sequence.
func (o Output[T]) Values(s *Simulator, id NodeID) []T { return o.ValuesFor(s, id, "") }

// ValuesFor returns the values node id emitted for an instance, in order.
func (o Output[T]) ValuesFor(s *Simulator, id NodeID, instance string) []T {
	var out []T
	if n := s.node(id); n != nil {
		for _, e := range n.emissions {
			if e.Name == o.name && e.Instance == instance {
				if v, ok := e.Value.(T); ok {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

// Emission is one value of an output, as the simulator recorded it.
type Emission struct {
	// Time is when the node emitted the value.
	Time int64
	// Node is the node that emitted it.
	Node NodeID
	// Name is the output's name.
	Name     string
	Instance string // "" for algorithms with a single instance
	// Value is the emitted value.
	Value any
}

// Note adds an annotation to the trace, for debugging: unlike fmt.Println it
// carries the time and the node, and keeps its place among the node's
// actions.
func (n *Node) Note(format string, args ...any) {
	n.runtime.AddAction(Action{typ: ActionNote, payload: fmt.Sprintf(format, args...)})
}

// RequestStop declares that, as far as this node is concerned, the run can
// end. With SimConfig.StopOnRequest the run ends after the instant in which
// every node that is not crashed has requested it. A restart clears the
// request.
func (n *Node) RequestStop() { n.runtime.AddAction(Action{typ: ActionStop}) }

// commitOutput records an emission and checks the semantics of its output.
func (c *committer) commitOutput(cs cause, t int64, n *Node, a Action) {
	e := Emission{Time: t, Node: n.id, Name: a.outName, Instance: a.instance, Value: a.payload}
	n.emissions = append(n.emissions, e)
	c.log.output(cs, t, e)
	if a.outSem == Once {
		key := once{a.outName, a.instance}
		if slices.Contains(n.emitted, key) {
			c.violation(cs, t, n, fmt.Sprintf("%s output more than once%s", a.outName, instanceSuffix(a.instance)))
		} else {
			n.emitted = append(n.emitted, key)
		}
	}
}

func instanceSuffix(instance string) string {
	if instance == "" {
		return ""
	}
	return " (instance " + instance + ")"
}

// Violation is a breach of the semantics of an output, detected by the
// simulator.
type Violation struct {
	// Time is when the node broke the semantics.
	Time int64
	// Node is the node that broke it.
	Node NodeID
	// Text says what was broken, e.g. "deliver output more than once".
	Text string
}

func (c *committer) violation(cs cause, t int64, n *Node, text string) {
	n.violations = append(n.violations, Violation{Time: t, Node: n.id, Text: text})
	c.log.violation(cs, t, text)
}

// Emissions returns the output values node id emitted, of every output,
// in order.
func (s *Simulator) Emissions(id NodeID) []Emission {
	if n := s.node(id); n != nil {
		return append([]Emission(nil), n.emissions...)
	}
	return nil
}

// Violations returns the violations of output semantics, by time and node.
func (s *Simulator) Violations() []Violation {
	var out []Violation
	for _, n := range s.nodes[1:] {
		out = append(out, n.violations...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Time != out[j].Time {
			return out[i].Time < out[j].Time
		}
		return out[i].Node < out[j].Node
	})
	return out
}
