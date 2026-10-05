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
//   - Crash, CrashRecover: scheduled crashes, for good or with a clean
//     restart;
//   - Random: random crashes and link failures (core.FailureConfig);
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
//		experiment.Option("crash", func(p experiment.Point, net faults.Net) faults.Faultload {
//			return faults.Crash(net.Last(p.Int("f")), 1)
//		}))
package faults

import "diasim/pkg/core"

// Faultload is a set of faults to inject into a run. The zero value is no
// faults; nil fields leave the configuration as it is when applied.
type Faultload struct {
	Crashes    map[core.NodeID]int64 // node → crash time
	Recoveries map[core.NodeID]int64 // node → recovery time
	Byzantine  *core.ByzantineConfig // the initial coalition and its adversary
	Threat     *core.ThreatModel     // what the adversary may do to correct nodes' messages
	Loss       core.LossModel        // message losses
	Random     *core.FailureConfig   // random crashes and link failures
	Marks      []core.Mark           // phase markers recorded in the trace
}

// None is the empty faultload.
func None() Faultload { return Faultload{} }

// Crash makes the nodes crash, for good, at time at.
func Crash(nodes []core.NodeID, at int64) Faultload {
	fl := Faultload{Crashes: map[core.NodeID]int64{}}
	for _, id := range nodes {
		fl.Crashes[id] = at
	}
	return fl
}

// CrashRecover makes the nodes crash at time at and recover (clean restart)
// at time back.
func CrashRecover(nodes []core.NodeID, at, back int64) Faultload {
	fl := Crash(nodes, at)
	fl.Recoveries = map[core.NodeID]int64{}
	for _, id := range nodes {
		fl.Recoveries[id] = back
	}
	return fl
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

// Random injects random crashes and link failures.
func Random(fc core.FailureConfig) Faultload { return Faultload{Random: &fc} }

// Mark adds a phase marker.
func Mark(at int64, label string) Faultload {
	return Faultload{Marks: []core.Mark{{Time: at, Label: label}}}
}

// Combine merges faultloads; later ones win on conflicts.
func Combine(fls ...Faultload) Faultload {
	var out Faultload
	for _, fl := range fls {
		for id, t := range fl.Crashes {
			if out.Crashes == nil {
				out.Crashes = map[core.NodeID]int64{}
			}
			out.Crashes[id] = t
		}
		for id, t := range fl.Recoveries {
			if out.Recoveries == nil {
				out.Recoveries = map[core.NodeID]int64{}
			}
			out.Recoveries[id] = t
		}
		if fl.Byzantine != nil {
			out.Byzantine = fl.Byzantine
		}
		if fl.Threat != nil {
			out.Threat = fl.Threat
		}
		if fl.Loss != nil {
			out.Loss = fl.Loss
		}
		if fl.Random != nil {
			out.Random = fl.Random
		}
		out.Marks = append(out.Marks, fl.Marks...)
	}
	return out
}

// Apply writes the faultload into a configuration: the fields it sets
// replace those of cfg (crashes and recoveries as a whole), its marks are
// appended.
func (fl Faultload) Apply(cfg *core.SimConfig) {
	if fl.Crashes != nil {
		cfg.ScheduledCrashes = fl.Crashes
	}
	if fl.Recoveries != nil {
		cfg.ScheduledRecoveries = fl.Recoveries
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
	if fl.Random != nil {
		cfg.Failures = fl.Random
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
