package thesis

import (
	"fmt"

	"diasim/examples/bracha"
	"diasim/examples/bully"
	"diasim/examples/flooding"
	"diasim/examples/flooding_naive"
	"diasim/examples/raft"
	"diasim/pkg/core"
)

// The measures exactly as the thesis computed them, from the final state of
// the nodes; the commands write them in the thesis CSV format, and the
// regression checks the standard measures (package metrics) against them.

// BroadcastResult is the outcome of a broadcast run, as in the thesis.
type BroadcastResult struct {
	Delivered    int // correct nodes that delivered the correct value
	AnyDelivered int // correct nodes that delivered any value
	TotalCorrect int
	Agreed       int // correct nodes in the largest group delivering the same value
}

// DeliveryRate is Delivered / TotalCorrect.
func (b BroadcastResult) DeliveryRate() float64 {
	if b.TotalCorrect == 0 {
		return 0
	}
	return float64(b.Delivered) / float64(b.TotalCorrect)
}

// AgreementRate is Agreed / AnyDelivered (1 if nothing was delivered).
func (b BroadcastResult) AgreementRate() float64 {
	if b.AnyDelivered == 0 {
		return 1
	}
	return float64(b.Agreed) / float64(b.AnyDelivered)
}

// BroadcastOutcome analyses a broadcast run of the given algorithm.
func BroadcastOutcome(sim *core.Simulator, algo string) BroadcastResult {
	value := map[string]func(*core.Simulator, core.NodeID) (any, bool){
		"flooding_naive": flooding_naive.ReceivedValue,
		"flooding_ack":   flooding.ReceivedValue,
		"bracha":         bracha.DeliveredValue,
	}[algo]
	var r BroadcastResult
	values := map[string]int{}
	for _, id := range IDs() {
		if !sim.IsCorrect(id) {
			continue
		}
		r.TotalCorrect++
		if v, ok := value(sim, id); ok {
			r.AnyDelivered++
			key := fmt.Sprintf("%v", v)
			values[key]++
			if v == CorrectValue {
				r.Delivered++
			}
		}
	}
	for _, c := range values {
		if c > r.Agreed {
			r.Agreed = c
		}
	}
	return r
}

// ElectionResult is the outcome of an election run, as in the thesis.
type ElectionResult struct {
	LeaderElected   bool
	LeaderCorrect   bool    // the elected leader is not Byzantine
	LeaderAgreement float64 // fraction of correct nodes agreeing on the same leader
	ValuesCommitted float64 // fraction of correct nodes that committed all values
	ValuesCorrect   float64 // fraction of correct nodes that committed the correct values
}

// ElectionOutcome analyses an election run of the given algorithm.
func ElectionOutcome(sim *core.Simulator, algo string) ElectionResult {
	ids := IDs()
	var r ElectionResult
	var leader core.NodeID
	switch algo {
	case "bully":
		if ls := bully.Leaders(sim, ids); len(ls) > 0 {
			leader = ls[0]
		}
	case "raft", "raft_pvcq":
		leader = raft.LeaderID(sim, ids)
	}
	r.LeaderElected = leader != ""
	if leader != "" {
		r.LeaderCorrect = !sim.IsByzantine(leader)
	}
	correctCount := 0
	if algo == "bully" {
		votes, max := map[core.NodeID]int{}, 0
		for _, id := range ids {
			if !sim.IsCorrect(id) {
				continue
			}
			correctCount++
			if l := bully.Leader(sim, id); l != "" {
				votes[l]++
				if votes[l] > max {
					max = votes[l]
				}
			}
		}
		if correctCount > 0 {
			r.LeaderAgreement = float64(max) / float64(correctCount)
		}
	} else {
		current := raft.CurrentLeader
		votes := map[core.NodeID]int{}
		for _, id := range ids {
			if !sim.IsCorrect(id) {
				continue
			}
			correctCount++
			if l := current(sim, id); l != "" {
				votes[l]++
			}
		}
		max := 0
		for _, c := range votes {
			if c > max {
				max = c
			}
		}
		if correctCount > 0 {
			r.LeaderAgreement = float64(max) / float64(correctCount)
		}
	}
	committed, correct := 0, 0
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		var cv []any
		switch algo {
		case "bully":
			cv = nil // Bully elects a leader, it does not replicate values
		case "raft", "raft_pvcq":
			cv = raft.Committed(sim, id)
		}
		if len(cv) < len(Values) {
			continue
		}
		committed++
		ok := true
		if algo == "bully" { // Bully: every value present, in any order
			have := map[string]bool{}
			for _, v := range cv {
				have[fmt.Sprintf("%v", v)] = true
			}
			for _, v := range Values {
				if !have[fmt.Sprintf("%v", v)] {
					ok = false
				}
			}
		} else { // Raft: the values as a prefix, in order
			for i, v := range Values {
				if cv[i] != v {
					ok = false
				}
			}
		}
		if ok {
			correct++
		}
	}
	if correctCount > 0 {
		r.ValuesCommitted = float64(committed) / float64(correctCount)
		r.ValuesCorrect = float64(correct) / float64(correctCount)
	}
	return r
}
