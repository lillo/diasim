package campaigns

import (
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/experiment"
	"github.com/lillo/diasim/pkg/metrics"
)

// The reference campaigns, declared with package experiment. Each has one
// declaration — the same measures — at two scales:
//   - quick (the default): n = 31 and ten fixed seeds, a few minutes, to
//     see the shape of the results and to check a change;
//   - full (Mode.Full): several n, independent replications with sequential
//     stopping, about an hour on 8 cores.

// Mode selects the scale of a campaign.
type Mode struct {
	Full      bool
	Ns        []int   // sizes (full)
	Min, Max  int     // replicas per scenario (full)
	HalfWidth float64 // sequential stopping (full)
}

func (m Mode) parameters(first experiment.Parameter, last experiment.Parameter) []experiment.Parameter {
	ns := []int{N}
	if m.Full {
		ns = m.Ns
	}
	maxF := 0
	for _, n := range ns {
		if 2*n/3 > maxF {
			maxF = 2 * n / 3
		}
	}
	return []experiment.Parameter{first, experiment.Ints("n", ns...), experiment.Range("f", 0, maxF), last}
}

func (m Mode) replications() experiment.Replications {
	if !m.Full {
		return experiment.Seeds(Seeds...)
	}
	return experiment.Replications{Min: m.Min, Max: m.Max, HalfWidth: m.HalfWidth}
}

func skipF(s experiment.Scenario) bool { return s.Int("f") > 2*s.Int("n")/3 }

// MaxByzantineN is the largest cluster of the Byzantine scenarios of the
// election campaign.
const MaxByzantineN = 31

// elected: at the end every correct node recognises the same leader, and
// that leader is correct.
func elected(r experiment.Run) bool {
	correct := metrics.Correct(r.Sim, r.Nodes)
	leaders := metrics.Leaders(r.Sim, r.Nodes)
	if len(correct) == 0 || len(leaders) != len(correct) {
		return false
	}
	l := core.NoNode
	for _, x := range leaders {
		if l != core.NoNode && x != l {
			return false
		}
		l = x
	}
	return r.Sim.IsCorrect(l)
}

// terminated: the run was not cut by its horizon (MaxTime).
func terminated(r experiment.Run) bool {
	return r.EndReason != "max time"
}

// ── Broadcast ────────────────────────────────────────────────────────────────

// BroadcastCampaign compares naive flooding, flooding with ACK and Bracha
// under crashes and Byzantine faults (cmd/broadcast).
func BroadcastCampaign(m Mode) experiment.Campaign {
	c := experiment.Campaign{
		Name:       "broadcast",
		Seed:       42,
		Parameters: m.parameters(experiment.Strings("failure", BroadcastFailures...), experiment.Strings("algorithm", BroadcastAlgorithms...)),
		Skip:       skipF,
		Build: func(s experiment.Scenario) core.SimConfig {
			return Broadcast(s.Int("n"), s.String("algorithm"), s.String("failure"), s.Int("f"))
		},
		Replications: m.replications(),
	}
	const broadcaster = "N0"
	c.Measures = []experiment.Measure{
		// validity is required only when the broadcaster is correct
		experiment.ProportionWhere("validity", func(r experiment.Run) (bool, bool) {
			return metrics.ValidityRate(r.Sim, r.Nodes, CorrectValue) == 1, r.Sim.IsCorrect(r.Sim.Nodes().ID(broadcaster))
		}),
		metrics.AgreementOf(),
		metrics.TotalityOf(),
		metrics.Latency(0.95),
		metrics.FirstBroadcastViolation(broadcaster, CorrectValue),
		experiment.Messages(),
		experiment.ProportionOf("terminated", terminated),
	}
	// The analysis is in pydiasim/examples/broadcast.py: the thresholds of
	// validity and the coverage of agreement and totality.
	return c
}

// ── Election ─────────────────────────────────────────────────────────────────

// ElectionCampaign compares Bully, Raft and Raft with Pre-Vote and
// CheckQuorum under crashes and Byzantine faults (cmd/election).
func ElectionCampaign(m Mode) experiment.Campaign {
	c := experiment.Campaign{
		Name:       "election",
		Seed:       42,
		Parameters: m.parameters(experiment.Strings("failure", ElectionFailures...), experiment.Strings("algorithm", ElectionAlgorithms...)),
		Skip: func(s experiment.Scenario) bool {
			// Neither Bully nor Raft tolerates Byzantine processes: the small
			// clusters show it, and on the largest one a run under attack
			// costs seconds (every forged message starts elections).
			byzantine := s.String("failure") != "crash_permanent"
			return skipF(s) || (byzantine && s.Int("n") > MaxByzantineN)
		},
		Build: func(s experiment.Scenario) core.SimConfig {
			return Election(s.Int("n"), s.String("algorithm"), s.String("failure"), s.Int("f"))
		},
		Replications: m.replications(),
	}
	// Bully elects a leader; Raft elects a leader and replicates Values.
	// The replication measures apply to Raft only, and success is each
	// algorithm's goal: the election for Bully, the replication for Raft.
	//
	// success is a liveness measure: the goal was reached within the
	// horizon. It says nothing about safety, which is measured apart (safe:
	// the committed logs of the correct nodes are consistent). Under a
	// Byzantine leader plain Raft reaches its goal more often than with
	// Pre-Vote and CheckQuorum, but with inconsistent logs more often too:
	// read success together with safe.
	replicates := func(s experiment.Scenario) bool { return s.String("algorithm") != "bully" }
	raftOnly := func(m experiment.Measure) experiment.Measure {
		eval := m.Eval
		m.Eval = func(r experiment.Run) experiment.Obs {
			if !replicates(r.Scenario) {
				return experiment.Obs{Missing: true}
			}
			return eval(r)
		}
		return m
	}
	committed := func(r experiment.Run) bool {
		return terminated(r) && metrics.ValuesCorrectRate(r.Sim, r.Nodes, Values, false) == 1
	}
	c.Measures = []experiment.Measure{
		experiment.ProportionOf("success", func(r experiment.Run) bool {
			if replicates(r.Scenario) {
				return committed(r)
			}
			return elected(r)
		}),
		experiment.ProportionOf("elected", elected),
		metrics.LeaderAgreementOf(),
		metrics.Election(),
		raftOnly(experiment.ProportionOf("committed", committed)),
		raftOnly(experiment.ValueOf("values_correct", func(r experiment.Run) float64 {
			return metrics.ValuesCorrectRate(r.Sim, r.Nodes, Values, false)
		})),
		raftOnly(metrics.CommitLatency(Values)),
		raftOnly(metrics.LogSafe()),
		raftOnly(metrics.FirstLogViolation()),
		experiment.Messages(),
		experiment.ProportionOf("terminated", terminated),
	}
	// The analysis is in pydiasim/examples/election.py: the thresholds and
	// the coverage of success, the coverage of safe, and the paired
	// comparison of Raft with and without Pre-Vote and CheckQuorum.
	return c
}
