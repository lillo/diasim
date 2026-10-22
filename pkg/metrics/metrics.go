// Package metrics computes standard measures on a finished run, from the
// outputs the nodes declared (package outputs), so that they apply to any
// algorithm that emits those outputs: broadcast measures on
// outputs.Deliver, replication and election measures on outputs.Commit and
// outputs.Leader.
//
// Each measure exists twice: as a function on the simulator, for a single
// simulation during development and in tests,
//
//	ok := metrics.Agreement(sim, ids)
//	t, done := metrics.DeliveryLatency(sim, ids, 0.95)
//
// and as an experiment.Measure, the constructors named ...Of or after the
// measure, for campaigns:
//
//	Measures: []experiment.Measure{metrics.AgreementOf(), metrics.Latency(0.95)}
//
// The measures are computed on the correct nodes: those neither crashed nor
// Byzantine at the end of the run (a node that crashed and recovered is
// correct).
//
// # Broadcast
//
//   - validity: every correct node delivered the broadcaster's value
//     (ValidityRate is the fraction that did);
//   - agreement: no two correct nodes delivered different values
//     (AgreementRate is the fraction that agree with the most delivered
//     value); it holds vacuously when nobody delivers;
//   - totality: either no correct node delivered or all did;
//   - latency: the time by which a fraction q of the correct nodes delivered;
//   - first violation: the time of the first violation of broadcast safety
//     (agreement, validity with a correct broadcaster, integrity).
//
// # Replication and election
//
//   - the committed values: ValuesCommittedRate, ValuesCorrectRate (in order
//     or as a set), CommitLatency;
//   - success: the run was not cut by the horizon and every correct node
//     committed the values. A liveness measure: it says nothing about
//     safety;
//   - safety: LogViolation, LogSafe — two correct nodes committed different
//     values at the same position (State Machine Safety);
//   - the leader: Leaders, LeaderAgreementRate, ElectionTime.
//
// Read liveness and safety together: an algorithm can reach its goal often
// and break safety, or stay safe by never deciding.
//
// The time measures are censored when the event never happens (Kaplan–Meier
// in package experiment), never replaced by an arbitrary value.
//
// Values are compared by type and content: "1" and 1 are different values,
// and values that Go cannot compare with == (slices, maps) are compared by
// content instead of causing a panic.
package metrics

import (
	"fmt"
	"sort"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
)

// valueKey identifies a value by its type and content, for comparing and
// grouping values of any type.
func valueKey(v any) string { return fmt.Sprintf("%T %#v", v, v) }

// same reports whether two values are the same by type and content.
func same(a, b any) bool { return valueKey(a) == valueKey(b) }

// Correct returns the nodes, among the given ones, neither crashed nor
// Byzantine at the end of the run.
func Correct(sim *core.Simulator, nodes []core.NodeID) []core.NodeID {
	var out []core.NodeID
	for _, id := range nodes {
		if sim.IsCorrect(id) {
			out = append(out, id)
		}
	}
	return out
}

// ── Broadcast ────────────────────────────────────────────────────────────────

// Deliveries returns what each correct node delivered (first delivery).
func Deliveries(sim *core.Simulator, nodes []core.NodeID) map[core.NodeID]any {
	out := map[core.NodeID]any{}
	for _, id := range Correct(sim, nodes) {
		for _, e := range sim.Emissions(id) {
			if e.Name == outputs.Deliver.Name() && e.Instance == "" {
				out[id] = e.Value
				break
			}
		}
	}
	return out
}

// ValidityRate is the fraction of correct nodes that delivered v (the
// delivery rate).
func ValidityRate(sim *core.Simulator, nodes []core.NodeID, v any) float64 {
	correct := Correct(sim, nodes)
	if len(correct) == 0 {
		return 0
	}
	d, n := Deliveries(sim, nodes), 0
	for _, id := range correct {
		if got, ok := d[id]; ok && same(got, v) {
			n++
		}
	}
	return float64(n) / float64(len(correct))
}

// AgreementRate is the fraction of the correct nodes that delivered
// something which agree on the most delivered value (1 if none
// delivered).
func AgreementRate(sim *core.Simulator, nodes []core.NodeID) float64 {
	d := Deliveries(sim, nodes)
	if len(d) == 0 {
		return 1
	}
	count := map[string]int{}
	best := 0
	for _, v := range d {
		k := valueKey(v)
		count[k]++
		if count[k] > best {
			best = count[k]
		}
	}
	return float64(best) / float64(len(d))
}

// Agreement: no two correct nodes delivered different values.
func Agreement(sim *core.Simulator, nodes []core.NodeID) bool { return AgreementRate(sim, nodes) == 1 }

// Totality: if a correct node delivered, every correct node delivered.
func Totality(sim *core.Simulator, nodes []core.NodeID) bool {
	d := Deliveries(sim, nodes)
	return len(d) == 0 || len(d) == len(Correct(sim, nodes))
}

// DeliveryLatency is the time by which a fraction q of the correct nodes
// had delivered; false if that never happened.
func DeliveryLatency(sim *core.Simulator, nodes []core.NodeID, q float64) (float64, bool) {
	correct := Correct(sim, nodes)
	var times []int64
	for _, id := range correct {
		for _, e := range sim.Emissions(id) {
			if e.Name == outputs.Deliver.Name() && e.Instance == "" {
				times = append(times, e.Time)
				break
			}
		}
	}
	need := int(q*float64(len(correct)) + 0.999999)
	if need == 0 {
		return 0, true
	}
	if len(times) < need {
		return 0, false
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	return float64(times[need-1]), true
}

// BroadcastViolation is the time of the first violation of the safety of a
// broadcast of v by broadcaster: a correct node delivers a value different
// from one another correct node delivered (agreement), or, if the
// broadcaster is correct, a value other than v (validity), or delivers
// twice (integrity). False if safety held throughout.
func BroadcastViolation(sim *core.Simulator, nodes []core.NodeID, broadcaster core.NodeID, v any) (float64, bool) {
	type del struct {
		t int64
		v any
	}
	var ds []del
	first := int64(-1)
	note := func(t int64) {
		if first < 0 || t < first {
			first = t
		}
	}
	correct := Correct(sim, nodes)
	for _, id := range correct {
		delivered := false
		for _, e := range sim.Emissions(id) {
			if e.Name == outputs.Deliver.Name() && e.Instance == "" {
				ds = append(ds, del{e.Time, e.Value})
				if delivered {
					note(e.Time) // integrity: a second delivery
				}
				delivered = true
			}
		}
	}
	sort.SliceStable(ds, func(i, j int) bool { return ds[i].t < ds[j].t })
	validity := sim.IsCorrect(broadcaster)
	var seen string
	for _, d := range ds {
		k := valueKey(d.v)
		if validity && !same(d.v, v) {
			note(d.t)
		}
		if seen == "" {
			seen = k
		} else if k != seen {
			note(d.t)
		}
	}
	return float64(first), first >= 0
}

// ── Replication and election ─────────────────────────────────────────────────

// Commits returns the sequence each correct node committed (outputs.Commit).
func Commits(sim *core.Simulator, nodes []core.NodeID) map[core.NodeID][]any {
	out := map[core.NodeID][]any{}
	for _, id := range Correct(sim, nodes) {
		out[id] = outputs.Commit.Values(sim, id)
	}
	return out
}

// matches reports whether a committed sequence contains the values: in
// order as a prefix (ordered), or as a set.
func matches(cv, values []any, ordered bool) bool {
	if len(cv) < len(values) {
		return false
	}
	if ordered {
		for i, v := range values {
			if !same(cv[i], v) {
				return false
			}
		}
		return true
	}
	have := map[string]bool{}
	for _, v := range cv {
		have[valueKey(v)] = true
	}
	for _, v := range values {
		if !have[valueKey(v)] {
			return false
		}
	}
	return true
}

// ValuesCommittedRate is the fraction of correct nodes that committed at
// least len(values) entries.
func ValuesCommittedRate(sim *core.Simulator, nodes []core.NodeID, values []any) float64 {
	c, n := Commits(sim, nodes), 0
	if len(c) == 0 {
		return 0
	}
	for _, cv := range c {
		if len(cv) >= len(values) {
			n++
		}
	}
	return float64(n) / float64(len(c))
}

// ValuesCorrectRate is the fraction of correct nodes whose committed
// sequence contains the values (in order if ordered, as a set otherwise).
func ValuesCorrectRate(sim *core.Simulator, nodes []core.NodeID, values []any, ordered bool) float64 {
	c, n := Commits(sim, nodes), 0
	if len(c) == 0 {
		return 0
	}
	for _, cv := range c {
		if matches(cv, values, ordered) {
			n++
		}
	}
	return float64(n) / float64(len(c))
}

// Leaders returns the leader each correct node recognises at the end (its
// last outputs.Leader).
func Leaders(sim *core.Simulator, nodes []core.NodeID) map[core.NodeID]core.NodeID {
	out := map[core.NodeID]core.NodeID{}
	last := outputs.Leader.Last(sim)
	for _, id := range Correct(sim, nodes) {
		if l, ok := last[id]; ok && l != core.NoNode {
			out[id] = l
		}
	}
	return out
}

// LeaderAgreementRate is the fraction of correct nodes that recognise the
// most recognised leader at the end.
func LeaderAgreementRate(sim *core.Simulator, nodes []core.NodeID) float64 {
	correct := Correct(sim, nodes)
	if len(correct) == 0 {
		return 0
	}
	count, best := map[core.NodeID]int{}, 0
	for _, l := range Leaders(sim, nodes) {
		count[l]++
		if count[l] > best {
			best = count[l]
		}
	}
	return float64(best) / float64(len(correct))
}

// ElectionTime is the first time a majority of the correct nodes recognised
// the same leader; false if that never happened.
func ElectionTime(sim *core.Simulator, nodes []core.NodeID) (float64, bool) {
	correct := Correct(sim, nodes)
	type ev struct {
		t    int64
		node core.NodeID
		l    core.NodeID
	}
	var evs []ev
	for _, id := range correct {
		for _, e := range sim.Emissions(id) {
			if e.Name == outputs.Leader.Name() && e.Instance == "" {
				l, ok := e.Value.(core.NodeID)
				if !ok {
					l = core.NoNode
				}
				evs = append(evs, ev{e.Time, id, l})
			}
		}
	}
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].t < evs[j].t })
	cur := map[core.NodeID]core.NodeID{}
	for i := 0; i < len(evs); {
		t := evs[i].t
		for ; i < len(evs) && evs[i].t == t; i++ {
			cur[evs[i].node] = evs[i].l
		}
		count := map[core.NodeID]int{}
		for _, l := range cur {
			if l != core.NoNode {
				count[l]++
				if 2*count[l] > len(correct) {
					return float64(t), true
				}
			}
		}
	}
	return 0, false
}

// LogViolation is the time of the first violation of state machine safety:
// two correct nodes have committed different values at the same position.
// False if the committed logs were always prefixes of one another.
func LogViolation(sim *core.Simulator, nodes []core.NodeID) (float64, bool) {
	type ev struct {
		t   int64
		pos int
		v   string
	}
	var evs []ev
	for _, id := range Correct(sim, nodes) {
		pos := 0
		for _, e := range sim.Emissions(id) {
			if e.Name == outputs.Commit.Name() && e.Instance == "" {
				evs = append(evs, ev{e.Time, pos, valueKey(e.Value)})
				pos++
			}
		}
	}
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].t < evs[j].t })
	at := map[int]string{}
	for _, e := range evs {
		if v, ok := at[e.pos]; ok && v != e.v {
			return float64(e.t), true
		}
		at[e.pos] = e.v
	}
	return 0, false
}

// AllCommitted is the time by which every correct node had committed
// len(values) entries; false if that never happened.
func AllCommitted(sim *core.Simulator, nodes []core.NodeID, values []any) (float64, bool) {
	last := int64(0)
	for _, id := range Correct(sim, nodes) {
		k := 0
		done := false
		for _, e := range sim.Emissions(id) {
			if e.Name == outputs.Commit.Name() && e.Instance == "" {
				k++
				if k == len(values) {
					if e.Time > last {
						last = e.Time
					}
					done = true
					break
				}
			}
		}
		if !done {
			return 0, false
		}
	}
	return float64(last), true
}
