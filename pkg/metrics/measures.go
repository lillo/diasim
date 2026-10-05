package metrics

import (
	"diasim/pkg/core"
	"diasim/pkg/experiment"
)

// The measures of the framework's core sets, for campaigns.

// Validity: every correct node delivered v.
func Validity(v any) experiment.Measure {
	return experiment.ProportionOf("validity", func(r experiment.Run) bool { return ValidityRate(r.Sim, r.Nodes, v) == 1 })
}

// ValidityRateOf: the fraction of correct nodes that delivered v.
func ValidityRateOf(v any) experiment.Measure {
	return experiment.ValueOf("validity_rate", func(r experiment.Run) float64 { return ValidityRate(r.Sim, r.Nodes, v) })
}

// AgreementOf: no two correct nodes delivered different values.
func AgreementOf() experiment.Measure {
	return experiment.ProportionOf("agreement", func(r experiment.Run) bool { return Agreement(r.Sim, r.Nodes) })
}

// AgreementRateOf: the fraction of the correct nodes that delivered
// something which agree on the most delivered value (AgreementRate).
func AgreementRateOf() experiment.Measure {
	return experiment.ValueOf("agreement_rate", func(r experiment.Run) float64 { return AgreementRate(r.Sim, r.Nodes) })
}

// TotalityOf: either no correct node delivered or all did.
func TotalityOf() experiment.Measure {
	return experiment.ProportionOf("totality", func(r experiment.Run) bool { return Totality(r.Sim, r.Nodes) })
}

// Latency: the time by which a fraction q of the correct nodes delivered.
func Latency(q float64) experiment.Measure {
	return experiment.TimeOf(latencyName(q), func(r experiment.Run) (float64, bool) {
		return DeliveryLatency(r.Sim, r.Nodes, q)
	})
}

func latencyName(q float64) string {
	return "latency_" + trimFloat(q*100)
}

func trimFloat(x float64) string {
	s := []byte{}
	n := int(x + 0.5)
	if n == 0 {
		return "0"
	}
	for n > 0 {
		s = append([]byte{byte('0' + n%10)}, s...)
		n /= 10
	}
	return string(s)
}

// FirstBroadcastViolation: the time of the first violation of broadcast
// safety (censored if none).
func FirstBroadcastViolation(broadcaster core.NodeID, v any) experiment.Measure {
	return experiment.TimeOf("first_violation", func(r experiment.Run) (float64, bool) {
		return BroadcastViolation(r.Sim, r.Nodes, broadcaster, v)
	})
}

// BroadcastSafe: safety held for the whole run.
func BroadcastSafe(broadcaster core.NodeID, v any) experiment.Measure {
	return experiment.ProportionOf("safe", func(r experiment.Run) bool {
		_, violated := BroadcastViolation(r.Sim, r.Nodes, broadcaster, v)
		return !violated
	})
}

// Success: replication reached its goal — the run was not cut by the
// horizon and every correct node committed the values (in order if
// ordered). A liveness measure: read it with LogSafe.
func Success(values []any, ordered bool) experiment.Measure {
	return experiment.ProportionOf("success", func(r experiment.Run) bool {
		return r.EndReason != "max time" && ValuesCorrectRate(r.Sim, r.Nodes, values, ordered) == 1
	})
}

// ValuesCorrectRateOf: the fraction of correct nodes that committed the
// values.
func ValuesCorrectRateOf(values []any, ordered bool) experiment.Measure {
	return experiment.ValueOf("values_correct", func(r experiment.Run) float64 {
		return ValuesCorrectRate(r.Sim, r.Nodes, values, ordered)
	})
}

// LeaderAgreementOf: the fraction of correct nodes that recognise the most
// recognised leader.
func LeaderAgreementOf() experiment.Measure {
	return experiment.ValueOf("leader_agreement", func(r experiment.Run) float64 { return LeaderAgreementRate(r.Sim, r.Nodes) })
}

// Election: the time a majority of correct nodes first recognised the same
// leader.
func Election() experiment.Measure {
	return experiment.TimeOf("election", func(r experiment.Run) (float64, bool) { return ElectionTime(r.Sim, r.Nodes) })
}

// CommitLatency: the time by which every correct node committed the values.
func CommitLatency(values []any) experiment.Measure {
	return experiment.TimeOf("commit_latency", func(r experiment.Run) (float64, bool) {
		return AllCommitted(r.Sim, r.Nodes, values)
	})
}

// FirstLogViolation: the time of the first violation of state machine
// safety (censored if none).
func FirstLogViolation() experiment.Measure {
	return experiment.TimeOf("first_violation", func(r experiment.Run) (float64, bool) {
		return LogViolation(r.Sim, r.Nodes)
	})
}

// LogSafe: the committed logs of the correct nodes stayed consistent.
func LogSafe() experiment.Measure {
	return experiment.ProportionOf("safe", func(r experiment.Run) bool {
		_, violated := LogViolation(r.Sim, r.Nodes)
		return !violated
	})
}
