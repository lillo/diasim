package thesis

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"

	"diasim/pkg/core"
	"diasim/pkg/experiment"
	"diasim/pkg/metrics"
)

// The campaigns of the thesis, declared with package experiment. In the
// default mode they reproduce the thesis: n = 31, the ten seeds, the
// measures of the thesis, the CSV files of the thesis (byte for byte). In
// the full mode (Mode.Full) they are the D0 campaigns: independent
// replications with sequential stopping, several n, the standard measures
// of the framework and the analyses (threshold, gap, coverage, paired
// comparison).

// Mode selects reproduction or the full campaign.
type Mode struct {
	Full      bool
	Ns        []int   // sizes (full mode)
	Min, Max  int     // replicas per point (full mode)
	HalfWidth float64 // sequential stopping (full mode)
}

func (m Mode) factors(first experiment.Factor, last experiment.Factor) []experiment.Factor {
	fs := []experiment.Factor{first}
	maxF := MaxF
	if m.Full {
		fs = append(fs, experiment.Ints("n", m.Ns...))
		maxF = 0
		for _, n := range m.Ns {
			if 2*n/3 > maxF {
				maxF = 2 * n / 3
			}
		}
	}
	return append(fs, experiment.Range("f", 0, maxF), last)
}

func (m Mode) replications() experiment.Replications {
	if !m.Full {
		return experiment.Seeds(Seeds...)
	}
	return experiment.Replications{Min: m.Min, Max: m.Max, HalfWidth: m.HalfWidth}
}

func sizeOf(p experiment.Point) int {
	if p.Has("n") {
		return p.Int("n")
	}
	return N
}

func skipF(p experiment.Point) bool { return p.Int("f") > 2*sizeOf(p)/3 }

// MaxByzantineN is the largest cluster of the Byzantine scenarios of the
// full election campaign.
const MaxByzantineN = 31

// terminated: the run was not cut by its horizon (MaxTime).
// elected: at the end every correct node recognises the same leader, and
// that leader is correct.
func elected(r experiment.Run) bool {
	correct := metrics.Correct(r.Sim, r.Nodes)
	leaders := metrics.Leaders(r.Sim, r.Nodes)
	if len(correct) == 0 || len(leaders) != len(correct) {
		return false
	}
	var l core.NodeID
	for _, x := range leaders {
		if l != "" && x != l {
			return false
		}
		l = x
	}
	return r.Sim.IsCorrect(l)
}

func terminated(r experiment.Run) bool {
	return r.EndReason != "max time"
}

// ── Broadcast robustness ─────────────────────────────────────────────────────

// BroadcastCampaign is the broadcast robustness campaign (cmd/robustness).
func BroadcastCampaign(m Mode) experiment.Campaign {
	c := experiment.Campaign{
		Name:    "broadcast-robustness",
		Seed:    42,
		Factors: m.factors(experiment.Strings("failure", BroadcastFailures...), experiment.Strings("algorithm", BroadcastAlgorithms...)),
		Skip:    skipF,
		Build: func(p experiment.Point) core.SimConfig {
			return Broadcast(sizeOf(p), p.String("algorithm"), p.String("failure"), p.Int("f"))
		},
		Replications: m.replications(),
	}
	if !m.Full {
		outcome := func(r experiment.Run) BroadcastResult { return BroadcastOutcome(r.Sim, r.Point.String("algorithm")) }
		c.Measures = []experiment.Measure{
			experiment.CountOf("delivered", func(r experiment.Run) float64 { return float64(outcome(r).Delivered) }),
			experiment.CountOf("any_delivered", func(r experiment.Run) float64 { return float64(outcome(r).AnyDelivered) }),
			experiment.CountOf("total_correct", func(r experiment.Run) float64 { return float64(outcome(r).TotalCorrect) }),
			experiment.CountOf("agreed", func(r experiment.Run) float64 { return float64(outcome(r).Agreed) }),
			experiment.ProportionOf("terminated", terminated),
		}
		return c
	}
	broadcaster := core.NodeID("N0")
	c.Measures = []experiment.Measure{
		// validity is required only when the broadcaster is correct
		experiment.ProportionWhere("validity", func(r experiment.Run) (bool, bool) {
			return metrics.ValidityRate(r.Sim, r.Nodes, CorrectValue) == 1, r.Sim.IsCorrect(broadcaster)
		}),
		metrics.AgreementOf(),
		metrics.TotalityOf(),
		metrics.Latency(0.95),
		metrics.FirstBroadcastViolation(broadcaster, CorrectValue),
		experiment.Messages(),
		experiment.ProportionOf("terminated", terminated),
	}
	bracha := func(p experiment.Point) int {
		if p.String("algorithm") == "bracha" {
			return (sizeOf(p) - 1) / 3
		}
		return -1
	}
	// The thresholds are on validity: beyond Bracha's F nobody delivers, so
	// agreement and totality hold vacuously and have no threshold. Two
	// levels: where validity collapses (0.5, comparable with the theory)
	// and up to where it holds reliably (0.95). Agreement and totality are
	// summarised by their coverage; the attacks of this campaign do not
	// break them (the coordinated SplitBrain does, see pkg/adversary).
	c.Analyses = []experiment.Analysis{
		experiment.Threshold{Measure: "validity", Over: "f", Theory: bracha, Level: 0.5},
		experiment.Threshold{Measure: "validity", Over: "f", Theory: bracha},
		experiment.Coverage{Measure: "agreement", Over: "f"},
		experiment.Coverage{Measure: "totality", Over: "f"},
	}
	return c
}

// WriteBroadcastCSV writes the runs of the reproduction mode in the format
// of the thesis (cmd/robustness/robustness_results.csv).
func WriteBroadcastCSV(w io.Writer, res *experiment.Results) error {
	cw := csv.NewWriter(w)
	cw.Write([]string{
		"algorithm", "failure_type", "n", "f", "seed", "repetition",
		"delivered_correct", "any_delivered", "total_correct",
		"delivery_rate", "agreed", "agreement_rate",
		"steps", "terminated",
	})
	for _, r := range res.Runs {
		b := BroadcastResult{
			Delivered: int(r.Obs["delivered"].Value), AnyDelivered: int(r.Obs["any_delivered"].Value),
			TotalCorrect: int(r.Obs["total_correct"].Value), Agreed: int(r.Obs["agreed"].Value),
		}
		cw.Write([]string{
			r.Point.String("algorithm"), r.Point.String("failure"),
			strconv.Itoa(N), strconv.Itoa(r.Point.Int("f")),
			strconv.FormatInt(r.Seed, 10), strconv.Itoa(r.Replica),
			strconv.Itoa(b.Delivered), strconv.Itoa(b.AnyDelivered), strconv.Itoa(b.TotalCorrect),
			fmt.Sprintf("%.4f", b.DeliveryRate()), strconv.Itoa(b.Agreed), fmt.Sprintf("%.4f", b.AgreementRate()),
			strconv.Itoa(r.Steps), strconv.FormatBool(r.Obs["terminated"].Value == 1),
		})
	}
	cw.Flush()
	return cw.Error()
}

// ── Election ─────────────────────────────────────────────────────────────────

// ElectionCampaign is the election campaign with the given algorithms:
// Bully and Raft (cmd/election_robustness), or all three
// (cmd/comparison, which adds the paired comparison Raft vs Raft_Robust).
func ElectionCampaign(name string, algos []string, m Mode) experiment.Campaign {
	c := experiment.Campaign{
		Name:    name,
		Seed:    42,
		Factors: m.factors(experiment.Strings("failure", ElectionFailures...), experiment.Strings("algorithm", algos...)),
		Skip: func(p experiment.Point) bool {
			// Neither Bully nor Raft tolerates Byzantine processes: the small
			// clusters show it, and on the largest one a run under attack
			// costs seconds (every forged message starts elections).
			byzantine := p.String("failure") != "crash_permanent"
			return skipF(p) || (m.Full && byzantine && p.Int("n") > MaxByzantineN)
		},
		Build: func(p experiment.Point) core.SimConfig {
			return Election(sizeOf(p), p.String("algorithm"), p.String("failure"), p.Int("f"))
		},
		Replications: m.replications(),
	}
	if !m.Full {
		outcome := func(r experiment.Run) ElectionResult { return ElectionOutcome(r.Sim, r.Point.String("algorithm")) }
		c.Measures = []experiment.Measure{
			experiment.ProportionOf("leader_elected", func(r experiment.Run) bool { return outcome(r).LeaderElected }),
			experiment.ProportionOf("leader_correct", func(r experiment.Run) bool { return outcome(r).LeaderCorrect }),
			experiment.ValueOf("leader_agreement", func(r experiment.Run) float64 { return outcome(r).LeaderAgreement }),
			experiment.ValueOf("values_committed", func(r experiment.Run) float64 { return outcome(r).ValuesCommitted }),
			experiment.ValueOf("values_correct", func(r experiment.Run) float64 { return outcome(r).ValuesCorrect }),
			experiment.ProportionOf("terminated", terminated),
		}
		return c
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
	replicates := func(p experiment.Point) bool { return p.String("algorithm") != "bully" }
	raftOnly := func(m experiment.Measure) experiment.Measure {
		eval := m.Eval
		m.Eval = func(r experiment.Run) experiment.Obs {
			if !replicates(r.Point) {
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
			if replicates(r.Point) {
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
	quorum := func(p experiment.Point) int {
		if p.String("failure") == "crash_permanent" && p.String("algorithm") != "bully" {
			return (sizeOf(p) - 1) / 2
		}
		return -1
	}
	// Two thresholds: where success collapses (0.5, comparable with the
	// theory) and up to where it holds reliably within the horizon (0.95:
	// near the quorum limit Raft is slower, and runs cut by the horizon
	// count as failures).
	c.Analyses = []experiment.Analysis{
		experiment.Threshold{Measure: "success", Over: "f", Theory: quorum, Level: 0.5},
		experiment.Threshold{Measure: "success", Over: "f", Theory: quorum},
		experiment.Coverage{Measure: "success", Over: "f"},
		experiment.Coverage{Measure: "safe", Over: "f"},
	}
	if len(algos) == 3 {
		c.Analyses = append(c.Analyses,
			experiment.Paired{Measure: "success", Factor: "algorithm", A: "raft_pvcq", B: "raft"})
	}
	return c
}

// WriteElectionCSV writes the runs of the reproduction mode in the format of
// the thesis (election_results.csv, comparison_results.csv).
func WriteElectionCSV(w io.Writer, res *experiment.Results) error {
	cw := csv.NewWriter(w)
	cw.Write([]string{
		"algorithm", "failure_type", "n", "f", "seed", "repetition",
		"leader_elected", "leader_correct", "leader_agreement",
		"values_committed", "values_correct",
		"steps", "terminated",
	})
	for _, r := range res.Runs {
		o := r.Obs
		cw.Write([]string{
			r.Point.String("algorithm"), r.Point.String("failure"),
			strconv.Itoa(N), strconv.Itoa(r.Point.Int("f")),
			strconv.FormatInt(r.Seed, 10), strconv.Itoa(r.Replica),
			strconv.FormatBool(o["leader_elected"].Value == 1), strconv.FormatBool(o["leader_correct"].Value == 1),
			fmt.Sprintf("%.4f", o["leader_agreement"].Value),
			fmt.Sprintf("%.4f", o["values_committed"].Value),
			fmt.Sprintf("%.4f", o["values_correct"].Value),
			strconv.Itoa(r.Steps), strconv.FormatBool(o["terminated"].Value == 1),
		})
	}
	cw.Flush()
	return cw.Error()
}
