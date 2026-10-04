// Package thesis holds the scenarios of the evaluation campaigns of the
// thesis that introduced DIASIM (I. Scarpanti): the broadcast robustness
// campaign (cmd/robustness) and the election campaigns
// (cmd/election_robustness, cmd/comparison). The commands run them in full;
// the regression test runs a subset and compares complete traces, so that
// every change to the simulator is checked on exactly the configurations the
// thesis measured.
package thesis

import (
	"io"

	"diasim/examples/bracha"
	"diasim/examples/bully"
	"diasim/examples/flooding"
	"diasim/examples/flooding_naive"
	"diasim/examples/raft"
	"diasim/examples/raft_robust"
	"diasim/pkg/adversary"
	"diasim/pkg/core"
	"diasim/pkg/topology"
)

// N is the number of nodes in every campaign; the nodes form a full mesh.
const N = 31

// MaxF is the largest number of faulty nodes tested (2n/3).
const MaxF = 2 * N / 3

// Seeds are the ten seeds of the campaigns.
var Seeds = func() []int64 {
	s := make([]int64, 10)
	for i := range s {
		s[i] = int64(i*17 + 42)
	}
	return s
}()

// IDs returns the node IDs N0..N30.
func IDs() []core.NodeID { return core.IDs("N", N) }

// faultyFollowers are the last f nodes (never N0, the initiator).
func faultyFollowers(ids []core.NodeID, f int) []core.NodeID {
	if f <= 0 {
		return nil
	}
	start := len(ids) - f
	if start < 1 {
		start = 1
	}
	return ids[start:]
}

// ── Broadcast robustness (cmd/robustness) ────────────────────────────────────

var (
	BroadcastAlgorithms = []string{"flooding_naive", "flooding_ack", "bracha"}
	BroadcastFailures   = []string{"crash_temporary", "crash_permanent", "byz_active", "byz_broadcaster"}
)

const (
	// BrachaF is the resilience Bracha is configured with, (n-1)/3.
	BrachaF = (N - 1) / 3
	// MaxStepsForACK cuts flooding with ACK, which may not terminate.
	MaxStepsForACK = 5000
	// CorrectValue is the value the initiator broadcasts.
	CorrectValue = "correct_value"
)

// BroadcastConfig is the configuration of one run of the broadcast campaign.
func BroadcastConfig(algo, failure string, f int, seed int64) core.SimConfig {
	cfg := Broadcast(N, algo, failure, f)
	cfg.Seed = seed
	return cfg
}

// Broadcast is a run of the broadcast campaign on n nodes (without seed).
// For n other than 31, Bracha is configured for f = (n-1)/3 and the step
// limit of flooding with ACK grows with n².
func Broadcast(n int, algo, failure string, f int) core.SimConfig {
	ids := core.IDs("N", n)
	cfg := core.SimConfig{
		Nodes: ids, Topology: topology.FullMesh(ids),
		Delay: &core.SeededDelay{Min: 1, Max: 10}, LogOutput: io.Discard,
	}
	switch algo {
	case "flooding_naive":
		cfg.Algorithm = &flooding_naive.Algorithm{Initiator: ids[0], Value: CorrectValue}
	case "flooding_ack":
		cfg.Algorithm = &flooding.Algorithm{Initiator: ids[0], Value: CorrectValue}
	case "bracha":
		cfg.Algorithm = &bracha.Algorithm{Broadcaster: ids[0], Value: CorrectValue, F: (n - 1) / 3}
	default:
		panic("thesis: unknown algorithm " + algo)
	}
	faulty := faultyFollowers(ids, f)
	switch failure {
	case "crash_temporary": // f nodes crash at t=1 and recover at t=15
		cfg.ScheduledCrashes, cfg.ScheduledRecoveries = map[core.NodeID]int64{}, map[core.NodeID]int64{}
		for _, id := range faulty {
			cfg.ScheduledCrashes[id], cfg.ScheduledRecoveries[id] = 1, 15
		}
		return cfg // runs to completion
	case "crash_permanent": // f nodes crash at t=1
		cfg.ScheduledCrashes = map[core.NodeID]int64{}
		for _, id := range faulty {
			cfg.ScheduledCrashes[id] = 1
		}
	case "byz_active": // f Byzantine followers forge and flood a fake value
		if f > 0 {
			var forged any
			switch algo {
			case "flooding_naive":
				forged = flooding_naive.Msg{Value: "FORGED"}
			case "flooding_ack":
				forged = flooding.Msg{Kind: "FLOOD", Value: "FORGED"}
			case "bracha":
				forged = bracha.Msg{Kind: "ECHO", Value: "FORGED"}
			}
			cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: faulty,
				Adversary: adversary.Intercept(adversary.ForgeAndFlood{ForgedValue: forged})}
		}
	case "byz_broadcaster": // the broadcaster equivocates, f-1 followers amplify
		if f >= 1 {
			byz := []core.NodeID{ids[0]}
			byz = append(byz, faultyFollowers(ids, f-1)...)
			var corrupt any
			switch algo {
			case "flooding_naive":
				corrupt = flooding_naive.Msg{Value: "EQUIVOCATED"}
			case "flooding_ack":
				corrupt = flooding.Msg{Kind: "FLOOD", Value: "EQUIVOCATED"}
			case "bracha":
				corrupt = bracha.Msg{Kind: "SEND", Value: "EQUIVOCATED"}
			}
			cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: byz,
				Adversary: adversary.Intercept(adversary.Equivocating{CorruptedValue: corrupt, CorruptFraction: 0.5})}
		}
	default:
		panic("thesis: unknown failure " + failure)
	}
	if algo == "flooding_ack" {
		cfg.MaxSteps = MaxStepsForACK * n * n / (N * N)
	}
	return cfg
}

// ── Election (cmd/election_robustness, cmd/comparison) ───────────────────────

var (
	// ElectionAlgorithms: the election campaign runs the first two, the
	// comparison campaign all three.
	ElectionAlgorithms = []string{"bully", "raft", "raft_robust"}
	ElectionFailures   = []string{"crash_permanent", "byz_active", "byz_leader"}
	// Values are the values the initiator asks to replicate.
	Values = []any{"v1", "v2", "v3"}
)

// ElectionMaxSteps bounds every election run.
const ElectionMaxSteps = 50000

// ElectionConfig is the configuration of one run of the election campaigns.
func ElectionConfig(algo, failure string, f int, seed int64) core.SimConfig {
	cfg := Election(N, algo, failure, f)
	cfg.Seed = seed
	return cfg
}

// Election is a run of the election campaigns on n nodes (without seed).
// For n other than 31 the step limit grows with n².
func Election(n int, algo, failure string, f int) core.SimConfig {
	ids := core.IDs("N", n)
	cfg := core.SimConfig{
		Nodes: ids, Topology: topology.FullMesh(ids),
		Delay: &core.SeededDelay{Min: 1, Max: 10}, LogOutput: io.Discard,
		MaxSteps: ElectionMaxSteps * n * n / (N * N),
	}
	switch algo {
	case "bully":
		cfg.Algorithm = &bully.Algorithm{Initiator: ids[0], Values: Values}
	case "raft":
		cfg.Algorithm = &raft.Algorithm{Initiator: ids[0], Values: Values}
	case "raft_robust":
		cfg.Algorithm = &raft_robust.Algorithm{Initiator: ids[0], Values: Values}
	default:
		panic("thesis: unknown algorithm " + algo)
	}
	faulty := faultyFollowers(ids, f)
	switch failure {
	case "crash_permanent": // f nodes crash at t=1
		cfg.ScheduledCrashes = map[core.NodeID]int64{}
		for _, id := range faulty {
			cfg.ScheduledCrashes[id] = 1
		}
	case "byz_active": // f Byzantine followers forge and flood a message
		if f > 0 {
			var forged any
			switch algo {
			case "bully":
				forged = bully.Msg{Kind: "REPLICATE", From: "FAKE", Values: []any{"FORGED"}}
			case "raft":
				forged = raft.Msg{Kind: "LOG_REQ", LeaderID: "FAKE", LTerm: 999}
			case "raft_robust":
				forged = raft_robust.Msg{Kind: "LOG_REQ", LeaderID: "FAKE", LTerm: 999}
			}
			cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: faulty,
				Adversary: adversary.Intercept(adversary.ForgeAndFlood{ForgedValue: forged})}
		}
	case "byz_leader": // the highest-priority node N(n-1) and f-1 followers are Byzantine
		if f >= 1 {
			byz := []core.NodeID{ids[n-1]}
			if f > 1 {
				byz = append(byz, faultyFollowers(ids, f)[:f-1]...)
			}
			var corrupt any
			switch algo {
			case "bully":
				corrupt = bully.Msg{Kind: "REPLICATE", From: ids[n-1], Values: []any{"FAKE1", "FAKE2", "FAKE3"}}
			case "raft":
				corrupt = raft.Msg{Kind: "LOG_REQ", LeaderID: ids[n-1], LTerm: 1, Suffix: []raft.LogEntry{{Term: 1, Value: "FAKE"}}}
			case "raft_robust":
				corrupt = raft_robust.Msg{Kind: "LOG_REQ", LeaderID: ids[n-1], LTerm: 1, Suffix: []raft_robust.LogEntry{{Term: 1, Value: "FAKE"}}}
			}
			cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: byz,
				Adversary: adversary.Intercept(adversary.Equivocating{CorruptedValue: corrupt, CorruptFraction: 0.5})}
		}
	default:
		panic("thesis: unknown failure " + failure)
	}
	return cfg
}
