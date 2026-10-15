// Package faults describes faultloads declaratively: which nodes fail, how
// and when, which are Byzantine and with which adversary, what the network
// does to messages. A Faultload is a value, built by small constructors and
// merged with Combine, then written into a simulation configuration with
// Apply:
//
//	net := faults.Net{IDs: cfg.Nodes}
//	fl := faults.Combine(
//		faults.Crash(net.Last(2), 1),             // the last two nodes crash at t=1
//		faults.Byzantine(net.Nodes("N3"), adv),   // N3 is Byzantine
//		faults.Lossy(network.Bernoulli{P: 0.05}), // 5% of the messages are lost
//	)
//	fl.Apply(&cfg)
//
// The constructors:
//
//   - Crash, CrashRecover: scheduled crashes, permanent or with a clean
//     restart (a core.Schedule);
//   - Failures: any failure model, e.g. random crashes and link failures
//     (core.FailureConfig);
//   - Byzantine: the initial coalition and its adversary, WithBudget for an
//     adaptive one;
//   - Threat: what the adversary may do to the messages of correct nodes
//     (core.ThreatModel);
//   - Lossy: message losses (a core.LossModel, e.g. network.Bernoulli);
//   - Mark: a phase marker in the trace;
//   - None: no faults.
//
// Net names the nodes that fail without hard-coding identifiers: First,
// Last, Except, All, Nodes.
//
// In experiment campaigns faultloads are the options of a factor
// (experiment.Faultloads), built per run from the point and the network:
//
//	experiment.Faultloads("failure",
//		experiment.Option("crash", func(s experiment.Scenario, net faults.Net) faults.Faultload {
//			return faults.Crash(net.Last(s.Int("f")), 1)
//		}))
package faults

import (
	"math/rand"

	"diasim/pkg/core"
)

// Faultload is a set of faults to inject into a run. The zero value is no
// faults; nil fields leave the configuration as it is when applied.
type Faultload struct {
	Failures  core.FailureModel     // crashes and link failures
	Byzantine *core.ByzantineConfig // the initial coalition and its adversary
	Threat    *core.ThreatModel     // what the adversary may do to correct nodes' messages
	Loss      core.LossModel        // message losses
	Marks     []core.Mark           // phase markers recorded in the trace
}

// None is the empty faultload.
func None() Faultload { return Faultload{} }

// Crash makes the nodes crash permanently at time at.
func Crash(nodes []core.NodeID, at int64) Faultload {
	return CrashRecover(nodes, at, 0)
}

// CrashRecover makes the nodes crash at time at and recover (clean restart)
// at time back (0: never).
func CrashRecover(nodes []core.NodeID, at, back int64) Faultload {
	s := core.Schedule{}
	for _, id := range nodes {
		s = append(s, core.Outage{Node: id, At: at, Until: back})
	}
	return Faultload{Failures: s}
}

// Byzantine makes the nodes the initial coalition of the adversary. With no
// nodes and a nil adversary it is the empty faultload.
func Byzantine(nodes []core.NodeID, adv core.Adversary) Faultload {
	if adv == nil {
		return Faultload{}
	}
	return Faultload{Byzantine: &core.ByzantineConfig{FixedByzantineNodes: nodes, Adversary: adv}}
}

// WithBudget sets the adversary's budget (for adaptive adversaries).
func (fl Faultload) WithBudget(b core.Budget) Faultload {
	if fl.Byzantine != nil {
		c := *fl.Byzantine
		c.Budget = b
		fl.Byzantine = &c
	}
	return fl
}

// Threat sets the threat model.
func Threat(t core.ThreatModel) Faultload { return Faultload{Threat: &t} }

// Lossy loses messages with the given model.
func Lossy(m core.LossModel) Faultload { return Faultload{Loss: m} }

// Failures injects the crashes and link failures of a failure model, e.g.
// a core.FailureConfig.
func Failures(m core.FailureModel) Faultload { return Faultload{Failures: m} }

// Mark adds a phase marker.
func Mark(at int64, label string) Faultload {
	return Faultload{Marks: []core.Mark{{Time: at, Label: label}}}
}

// Combine merges faultloads: the failures of all of them happen (a node or
// link is down whenever one of them says so), the marks of all of them are
// recorded; for the other fields, later ones win.
func Combine(fls ...Faultload) Faultload {
	var out Faultload
	for _, fl := range fls {
		out.Failures = both(out.Failures, fl.Failures)
		if fl.Byzantine != nil {
			out.Byzantine = fl.Byzantine
		}
		if fl.Threat != nil {
			out.Threat = fl.Threat
		}
		if fl.Loss != nil {
			out.Loss = fl.Loss
		}
		out.Marks = append(out.Marks, fl.Marks...)
	}
	return out
}

// Apply writes the faultload into a configuration: the fields it sets
// replace those of cfg, its marks are appended.
func (fl Faultload) Apply(cfg *core.SimConfig) {
	if fl.Failures != nil {
		cfg.Failures = fl.Failures
	}
	if fl.Byzantine != nil {
		cfg.Byzantine = fl.Byzantine
	}
	if fl.Threat != nil {
		cfg.Threat = *fl.Threat
	}
	if fl.Loss != nil {
		cfg.Loss = fl.Loss
	}
	cfg.Marks = append(cfg.Marks, fl.Marks...)
}

// Net is the set of nodes of a run, to choose which ones fail.
type Net struct {
	IDs []core.NodeID // the nodes of the run, in order
}

// All returns every node.
func (n Net) All() []core.NodeID { return append([]core.NodeID(nil), n.IDs...) }

// First returns the first k nodes (all of them if k exceeds their number).
func (n Net) First(k int) []core.NodeID { return n.IDs[:clamp(k, len(n.IDs))] }

// Last returns the last k nodes (all of them if k exceeds their number).
func (n Net) Last(k int) []core.NodeID { return n.IDs[len(n.IDs)-clamp(k, len(n.IDs)):] }

// Nodes returns the given nodes (a readable way to name them).
func (n Net) Nodes(ids ...core.NodeID) []core.NodeID { return ids }

// Except returns every node but the given ones.
func (n Net) Except(ids ...core.NodeID) []core.NodeID {
	skip := map[core.NodeID]bool{}
	for _, id := range ids {
		skip[id] = true
	}
	var out []core.NodeID
	for _, id := range n.IDs {
		if !skip[id] {
			out = append(out, id)
		}
	}
	return out
}

func clamp(k, n int) int {
	if k < 0 {
		return 0
	}
	if k > n {
		return n
	}
	return k
}

// both is the failure model with the outages of a and of b (either may be
// nil). Two schedules make one schedule.
func both(a, b core.FailureModel) core.FailureModel {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	sa, okA := a.(core.Schedule)
	sb, okB := b.(core.Schedule)
	if okA && okB {
		return append(append(core.Schedule{}, sa...), sb...)
	}
	return combined{a, b}
}

// combined draws the outages of each model in turn, from the same stream.
type combined []core.FailureModel

func (c combined) Outages(nodes []core.NodeID, topo core.TopologyReader, rng *rand.Rand) []core.Outage {
	var out []core.Outage
	for _, m := range c {
		out = append(out, m.Outages(nodes, topo, rng)...)
	}
	return out
}
