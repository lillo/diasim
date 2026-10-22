package metrics

import (
	"github.com/lillo/diasim/pkg/experiment"
)

// The measures as experiment.Measure, for campaigns. The name of each
// measure (the column of the results) is in parentheses. The broadcast and
// the replication measures of safety share their names ("first_violation",
// "safe"): to use both in one campaign, rename one by setting its Name.

// Validity measures whether every node up at the end delivered v (a proportion,
// "validity").
func Validity(v any) experiment.Measure {
	return experiment.ProportionOf("validity", func(r experiment.Run) bool { return ValidityRate(r.Sim, r.Nodes, v) == 1 })
}

// ValidityRateOf measures the fraction of nodes up at the end that delivered v (a
// value, "validity_rate").
func ValidityRateOf(v any) experiment.Measure {
	return experiment.ValueOf("validity_rate", func(r experiment.Run) float64 { return ValidityRate(r.Sim, r.Nodes, v) })
}

// AgreementOf measures whether no two nodes up at the end delivered different
// values (a proportion, "agreement"). It holds vacuously when nobody
// delivers.
func AgreementOf() experiment.Measure {
	return experiment.ProportionOf("agreement", func(r experiment.Run) bool { return Agreement(r.Sim, r.Nodes) })
}

// AgreementRateOf measures the fraction of the nodes up at the end that delivered
// something which agree on the most delivered value (a value,
// "agreement_rate"; see AgreementRate).
func AgreementRateOf() experiment.Measure {
	return experiment.ValueOf("agreement_rate", func(r experiment.Run) float64 { return AgreementRate(r.Sim, r.Nodes) })
}

// TotalityOf measures whether either no node up at the end delivered or all did (a
// proportion, "totality").
func TotalityOf() experiment.Measure {
	return experiment.ProportionOf("totality", func(r experiment.Run) bool { return Totality(r.Sim, r.Nodes) })
}

// Latency measures the time by which a fraction q of the nodes up at the end
// delivered (a time, "latency_95" for q = 0.95; censored if it never
// happened).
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

// FirstBroadcastViolation measures the time of the first violation of
// broadcast safety (a time, "first_violation"; censored if none; see
// BroadcastViolation). The broadcaster is given by name, since a measure is
// declared before the nodes of a run exist.
func FirstBroadcastViolation(broadcaster string, v any) experiment.Measure {
	return experiment.TimeOf("first_violation", func(r experiment.Run) (float64, bool) {
		return BroadcastViolation(r.Sim, r.Nodes, r.Sim.Nodes().ID(broadcaster), v)
	})
}

// BroadcastSafe measures whether broadcast safety held for the whole run (a
// proportion, "safe"). The broadcaster is given by name, since a measure is
// declared before the nodes of a run exist.
func BroadcastSafe(broadcaster string, v any) experiment.Measure {
	return experiment.ProportionOf("safe", func(r experiment.Run) bool {
		_, violated := BroadcastViolation(r.Sim, r.Nodes, r.Sim.Nodes().ID(broadcaster), v)
		return !violated
	})
}

// Success measures whether replication reached its goal — the run was not
// cut by the horizon and every node up at the end committed the values, in order
// if ordered (a proportion, "success"). A liveness measure: read it with
// LogSafe.
func Success(values []any, ordered bool) experiment.Measure {
	return experiment.ProportionOf("success", func(r experiment.Run) bool {
		return r.EndReason != "max time" && ValuesCorrectRate(r.Sim, r.Nodes, values, ordered) == 1
	})
}

// ValuesCorrectRateOf measures the fraction of nodes up at the end that committed
// the values (a value, "values_correct"; see ValuesCorrectRate).
func ValuesCorrectRateOf(values []any, ordered bool) experiment.Measure {
	return experiment.ValueOf("values_correct", func(r experiment.Run) float64 {
		return ValuesCorrectRate(r.Sim, r.Nodes, values, ordered)
	})
}

// LeaderAgreementOf measures the fraction of nodes up at the end that recognise
// the most recognised leader at the end (a value, "leader_agreement").
func LeaderAgreementOf() experiment.Measure {
	return experiment.ValueOf("leader_agreement", func(r experiment.Run) float64 { return LeaderAgreementRate(r.Sim, r.Nodes) })
}

// Election measures the time a majority of the nodes up at the end first
// recognised the same leader (a time, "election"; censored if never).
func Election() experiment.Measure {
	return experiment.TimeOf("election", func(r experiment.Run) (float64, bool) { return ElectionTime(r.Sim, r.Nodes) })
}

// CommitLatency measures the time by which every node up at the end committed
// len(values) entries (a time, "commit_latency"; censored if never).
func CommitLatency(values []any) experiment.Measure {
	return experiment.TimeOf("commit_latency", func(r experiment.Run) (float64, bool) {
		return AllCommitted(r.Sim, r.Nodes, values)
	})
}

// FirstLogViolation measures the time of the first violation of State
// Machine Safety (a time, "first_violation"; censored if none; see
// LogViolation).
func FirstLogViolation() experiment.Measure {
	return experiment.TimeOf("first_violation", func(r experiment.Run) (float64, bool) {
		return LogViolation(r.Sim, r.Nodes)
	})
}

// LogSafe measures whether the committed logs of the nodes up at the end stayed
// consistent for the whole run (a proportion, "safe").
func LogSafe() experiment.Measure {
	return experiment.ProportionOf("safe", func(r experiment.Run) bool {
		_, violated := LogViolation(r.Sim, r.Nodes)
		return !violated
	})
}
