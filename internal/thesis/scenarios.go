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
	// BroadcastHorizon is the horizon of the broadcast runs: flooding with
	// ACK may retry forever.
	BroadcastHorizon int64 = 300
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
		MaxTime: BroadcastHorizon,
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
				Adversary: adversary.ForgeAndFlood{ForgedValue: forged}}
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
	return cfg
}

// ── Election (cmd/election_robustness, cmd/comparison) ───────────────────────

var (
	// ElectionAlgorithms: the election campaign runs the first two, the
	// comparison campaign all three.
	ElectionAlgorithms = []string{"bully", "raft", "raft_pvcq"}
	ElectionFailures   = []string{"crash_permanent", "byz_active", "byz_leader"}
	// Values are the values the initiator asks to replicate.
	Values = []any{"v1", "v2", "v3"}
)

// ElectionHorizon is the horizon of the election runs: the leader sends
// heartbeats forever, a run that reaches its goal ends with StopWhen.
const ElectionHorizon int64 = 1000

// Raft's timing: the paper requires broadcastTime << electionTimeout
// (§5.6). Delays go up to 10, a round trip up to 20: the election timeout
// is ten times the maximum delay. With the defaults (15) elections keep
// splitting the votes on large clusters.
const (
	raftElectionTimeout   int64 = 100
	raftHeartbeatInterval int64 = 20
)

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
		MaxTime: ElectionHorizon,
	}
	switch algo {
	case "bully":
		cfg.Algorithm = &bully.Algorithm{Cluster: ids, MaxDelay: 10}
		cfg.StopWhen = bully.Done(ids) // the leader never stops sending heartbeats
	case "raft":
		cfg.Algorithm = &raft.Algorithm{Cluster: ids, Initiator: ids[0], Values: Values,
			ElectionTimeout: raftElectionTimeout, HeartbeatInterval: raftHeartbeatInterval, RetryInterval: raftElectionTimeout}
		cfg.StopWhen = raft.Done(ids, Values) // the leader never stops sending heartbeats
	case "raft_pvcq":
		cfg.Algorithm = &raft.Algorithm{Cluster: ids, Initiator: ids[0], Values: Values, PreVote: true, CheckQuorum: true,
			ElectionTimeout: raftElectionTimeout, HeartbeatInterval: raftHeartbeatInterval, RetryInterval: raftElectionTimeout}
		cfg.StopWhen = raft.Done(ids, Values)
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
				forged = bully.Coordinator{}
			case "raft", "raft_pvcq":
				forged = raft.AppendEntries{Term: 999, Leader: "FAKE"}
			}
			cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: faulty,
				Adversary: adversary.ForgeAndFlood{ForgedValue: forged}}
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
				corrupt = bully.Coordinator{}
			case "raft", "raft_pvcq":
				corrupt = raft.AppendEntries{Term: 1, Leader: ids[n-1], Entries: []raft.Entry{{Term: 1, Value: "FAKE"}}}
			}
			cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: byz,
				Adversary: adversary.Intercept(adversary.Equivocating{CorruptedValue: corrupt, CorruptFraction: 0.5})}
		}
	default:
		panic("thesis: unknown failure " + failure)
	}
	return cfg
}
