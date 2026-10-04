package core

import (
	"fmt"
	"sort"
)

// OutputKind is the kind of an output: an observable fact a node declares,
// such as delivering a message, deciding a value or recognising a leader.
// Specifications and metrics are written on outputs, not on a node's
// private state.
type OutputKind string

// Predefined kinds. Each has a semantics the simulator checks and the
// metrics rely on; a custom kind, core.OutputKind("token"), has none.
const (
	Deliver  OutputKind = "deliver"  // once per instance (integrity)
	Decide   OutputKind = "decide"   // once per instance
	Commit   OutputKind = "commit"   // a sequence: the i-th output is position i
	Leader   OutputKind = "leader"   // current value, may change
	Parent   OutputKind = "parent"   // current value (trees)
	Role     OutputKind = "role"     // current value (colouring, MIS, clusters)
	Estimate OutputKind = "estimate" // current value, numeric (aggregation, clocks)
	EnterCS  OutputKind = "enter_cs" // with ExitCS, a pair (mutual exclusion)
	ExitCS   OutputKind = "exit_cs"
)

// Output is one output of a node.
type Output struct {
	Time     int64
	Node     NodeID
	Kind     OutputKind
	Instance string // "" for algorithms with a single instance
	Value    any
}

// Output declares an output of the node, recorded in the trace when the
// handler returns (a node that crashes in between produces nothing).
func (n *Node) Output(kind OutputKind, value any) { n.OutputFor("", kind, value) }

// OutputFor declares an output of one instance of the algorithm (e.g. the
// broadcast of one sender, the consensus of one slot).
func (n *Node) OutputFor(instance string, kind OutputKind, value any) {
	n.runtime.AddAction(Action{Type: actionOutput, Payload: value, outKind: kind, instance: instance})
}

// Deliver declares the delivery of value: Output(Deliver, value).
func (n *Node) Deliver(value any) { n.Output(Deliver, value) }

// Decide declares the decision value: Output(Decide, value).
func (n *Node) Decide(value any) { n.Output(Decide, value) }

// SetLeader declares the leader the node recognises: Output(Leader, id).
func (n *Node) SetLeader(id NodeID) { n.Output(Leader, id) }

// EnterCS declares that the node enters the critical section.
func (n *Node) EnterCS() { n.Output(EnterCS, nil) }

// ExitCS declares that the node leaves the critical section.
func (n *Node) ExitCS() { n.Output(ExitCS, nil) }

// Note adds an annotation to the trace, for debugging: unlike fmt.Println it
// carries the time and the node, and keeps its place among the node's
// actions in both engines.
func (n *Node) Note(format string, args ...any) {
	n.runtime.AddAction(Action{Type: actionNote, Payload: fmt.Sprintf(format, args...)})
}

// RequestStop declares that, as far as this node is concerned, the run can
// end. With SimConfig.StopOnRequest the run ends after the instant in which
// every node that is not crashed has requested it. A restart clears the
// request.
func (n *Node) RequestStop() { n.runtime.AddAction(Action{Type: actionStop}) }

// commitOutput records an output and checks the semantics of its kind.
func (c *committer) commitOutput(cs cause, t int64, n *Node, a Action) {
	o := Output{Time: t, Node: n.id, Kind: a.outKind, Instance: a.instance, Value: a.Payload}
	n.outputs = append(n.outputs, o)
	c.log.output(cs, t, o)
	key := a.instance + "\x00" + string(a.outKind)
	switch a.outKind {
	case Deliver, Decide:
		if n.emitted == nil {
			n.emitted = make(map[string]bool)
		}
		if n.emitted[key] {
			c.violation(cs, t, n, fmt.Sprintf("%s output more than once%s", a.outKind, instanceSuffix(a.instance)))
		}
		n.emitted[key] = true
	case EnterCS:
		if n.inCS {
			c.violation(cs, t, n, "enter_cs while already in the critical section")
		}
		n.inCS = true
	case ExitCS:
		if !n.inCS {
			c.violation(cs, t, n, "exit_cs outside the critical section")
		}
		n.inCS = false
	}
}

func instanceSuffix(instance string) string {
	if instance == "" {
		return ""
	}
	return " (instance " + instance + ")"
}

// Violation is a breach of the semantics of an output kind, detected by the
// simulator.
type Violation struct {
	Time int64
	Node NodeID
	Text string
}

func (c *committer) violation(cs cause, t int64, n *Node, text string) {
	n.violations = append(n.violations, Violation{Time: t, Node: n.id, Text: text})
	c.log.violation(cs, t, text)
}

// Outputs returns the outputs of node id, in the order it produced them.
func (s *Simulator) Outputs(id NodeID) []Output {
	if n := s.nodes[id]; n != nil {
		return append([]Output(nil), n.outputs...)
	}
	return nil
}

// Violations returns the violations of output semantics, by time and node.
func (s *Simulator) Violations() []Violation {
	var out []Violation
	for _, id := range s.cfg.Nodes {
		out = append(out, s.nodes[id].violations...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Time != out[j].Time {
			return out[i].Time < out[j].Time
		}
		return out[i].Node < out[j].Node
	})
	return out
}

// OutputsOf returns, for every node that produced an output of the given
// kind (single instance), the last such value. A value of another type than
// T is skipped.
func OutputsOf[T any](s *Simulator, kind OutputKind) map[NodeID]T {
	out := make(map[NodeID]T)
	for _, id := range s.cfg.Nodes {
		for _, o := range s.nodes[id].outputs {
			if o.Kind == kind && o.Instance == "" {
				if v, ok := o.Value.(T); ok {
					out[id] = v
				}
			}
		}
	}
	return out
}
