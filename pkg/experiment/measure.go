package experiment

import (
	"fmt"
	"strings"

	"github.com/lillo/diasim/pkg/core"
)

// Run is a finished run, as the measures see it.
type Run struct {
	Scenario    Scenario        // the scenario
	Replica     int             // the index of the replica of this scenario
	Seed        int64           // the seed of the run
	Replication int             // the replication of the run
	Config      core.SimConfig  // the configuration the run was built from
	Sim         *core.Simulator // finished: read it with Inspect, Emissions, Violations...
	Nodes       []core.NodeID   // the nodes of the run
	Steps       int             // events processed
	End         int64           // time of the last event
	EndReason   string          // see core.Simulator.EndReason

}

// Up returns the nodes up at the end of the run: neither crashed nor
// Byzantine (core.Simulator.IsUp).
func (r Run) Up() []core.NodeID {
	var out []core.NodeID
	for _, id := range r.Nodes {
		if r.Sim.IsUp(id) {
			out = append(out, id)
		}
	}
	return out
}

// Kind says how a measure is aggregated across replicas. Its zero value is
// no kind: a Measure must say its kind (the constructors do).
type Kind int

const (
	// Proportion: yes or no per run; aggregated as a probability with a
	// Wilson interval.
	Proportion Kind = iota + 1
	// Value: a number per run; mean with a t interval, quantiles.
	Value
	// Count: a count per run (messages, steps); like Value.
	Count
	// Time: the time of an event that some runs do not reach (censored);
	// aggregated with Kaplan–Meier (median, quantiles of the survival).
	Time
)

// String returns the name of the kind ("proportion", "value", "count",
// "time").
func (k Kind) String() string {
	if k < Proportion || k > Time {
		return fmt.Sprintf("Kind(%d)", int(k))
	}
	return [...]string{"proportion", "value", "count", "time"}[k-1]
}

// Obs is the observation of a measure on one run.
type Obs struct {
	// Value: 1 or 0 for a Proportion, the number for a Value or Count, the
	// time for a Time.
	Value float64 `json:"v"`
	// Censored: for a Time, the event did not happen by the end of the run
	// (Value is then the end).
	Censored bool `json:"censored,omitempty"`
	// Missing: the measure does not apply to this run (e.g. validity when
	// the broadcaster is Byzantine).
	Missing bool `json:"missing,omitempty"`
}

// Measure is what is measured on every run. The constructors
// (ProportionOf, ValueOf, ...) fill it; a Measure can also be adapted, e.g.
// wrapping Eval to mark some runs Missing.
type Measure struct {
	// Name of the measure in the results (a column, a key of Obs).
	Name string
	// Kind decides the statistic across replicas.
	Kind Kind
	// Eval observes the measure on a finished run.
	Eval func(r Run) Obs
}

// ProportionOf measures a yes/no property of a run.
func ProportionOf(name string, f func(r Run) bool) Measure {
	return Measure{Name: name, Kind: Proportion, Eval: func(r Run) Obs { return Obs{Value: b2f(f(r))} }}
}

// ProportionWhere measures a yes/no property where it applies (applies =
// false leaves the run out of that measure).
func ProportionWhere(name string, f func(r Run) (holds, applies bool)) Measure {
	return Measure{Name: name, Kind: Proportion, Eval: func(r Run) Obs {
		h, a := f(r)
		return Obs{Value: b2f(h), Missing: !a}
	}}
}

// ValueOf measures a number.
func ValueOf(name string, f func(r Run) float64) Measure {
	return Measure{Name: name, Kind: Value, Eval: func(r Run) Obs { return Obs{Value: f(r)} }}
}

// CountOf measures a count.
func CountOf(name string, f func(r Run) float64) Measure {
	return Measure{Name: name, Kind: Count, Eval: func(r Run) Obs { return Obs{Value: f(r)} }}
}

// TimeOf measures the time of an event; observed = false when the run ended
// without it. The observation is then censored at the horizon
// (SimConfig.MaxTime): the run was watched until then, even if it ran out of
// events before, and an event that did not happen by the horizon did not
// happen within it. A run that a stop condition ended early is censored when
// it stopped.
func TimeOf(name string, f func(r Run) (t float64, observed bool)) Measure {
	return Measure{Name: name, Kind: Time, Eval: func(r Run) Obs {
		t, ok := f(r)
		if !ok {
			return Obs{Value: float64(censoredAt(r)), Censored: true}
		}
		return Obs{Value: t}
	}}
}

// censoredAt is the end of the observation of a run: its horizon, unless a
// stop condition ended it before.
func censoredAt(r Run) int64 {
	if strings.HasPrefix(r.EndReason, "stopped") || r.Config.MaxTime <= 0 {
		return r.End
	}
	return r.Config.MaxTime
}

// Steps is the number of events of the run.
func Steps() Measure {
	return CountOf("steps", func(r Run) float64 { return float64(r.Steps) })
}

// Messages is the number of messages sent.
func Messages() Measure {
	return CountOf("messages", func(r Run) float64 { return float64(r.Sim.Count(core.KindMsgSend)) })
}

// Terminated: the run was not cut by the horizon (MaxTime): it ended by
// itself or by a stop condition (StopWhen, StopOnRequest).
func Terminated() Measure {
	return ProportionOf("terminated", func(r Run) bool { return r.EndReason != "max time" })
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
