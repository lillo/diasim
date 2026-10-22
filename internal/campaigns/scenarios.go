// Package campaigns holds the reference campaigns of DIASIM: the broadcast
// campaign (naive flooding, flooding with ACK, Bracha; cmd/broadcast) and
// the election campaign (Bully, Raft, Raft with Pre-Vote and CheckQuorum;
// cmd/election), under crashes and Byzantine faults.
//
// The scenarios are also a regression test: TestReferenceScenarios runs a
// subset and compares complete traces, so that every change to the
// simulator is checked on the same configurations.
package campaigns

import (
	"io"

	"github.com/lillo/diasim/examples/broadcast/ackflood"
	"github.com/lillo/diasim/examples/broadcast/bracha"
	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/examples/consensus/raft"
	"github.com/lillo/diasim/examples/election/bully"
	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/faults"
	"github.com/lillo/diasim/pkg/topology"
)

// N is the number of nodes of the quick campaigns and of the regression
// scenarios; the nodes always form a full mesh.
const N = 31

// Seeds are the ten seeds of the quick campaigns.
var Seeds = func() []int64 {
	s := make([]int64, 10)
	for i := range s {
		s[i] = int64(i*17 + 42)
	}
	return s
}()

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

// ── Broadcast (cmd/broadcast) ─────────────────────────────────────────────────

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

// Broadcast is a run of the broadcast campaign on n nodes, f of them
// faulty (without seed). Bracha is configured for F = (n-1)/3.
func Broadcast(n int, algo, failure string, f int) core.SimConfig {
	nodes := core.Numbered("N", n)
	ids := nodes.All()
	cfg := core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
		Delay: &core.SeededDelay{Min: 1, Max: 10}, LogOutput: io.Discard,
		MaxTime: BroadcastHorizon,
	}
	switch algo {
	case "flooding_naive":
		cfg.Algorithm = &naiveflood.Algorithm{Initiator: ids[0], Value: CorrectValue}
	case "flooding_ack":
		cfg.Algorithm = &ackflood.Algorithm{Initiator: ids[0], Value: CorrectValue, RetryInterval: 21}
	case "bracha":
		cfg.Algorithm = &bracha.Algorithm{Broadcaster: ids[0], Value: CorrectValue, F: (n - 1) / 3}
	default:
		panic("campaigns: unknown algorithm " + algo)
	}
	faulty := faultyFollowers(ids, f)
	switch failure {
	case "crash_temporary": // f nodes crash at t=1 and recover at t=15
		cfg.Failures = faults.CrashRecover(faulty, 1, 15)
		return cfg // runs to completion
	case "crash_permanent": // f nodes crash at t=1
		cfg.Failures = faults.Crash(faulty, 1)
	case "byz_active": // f Byzantine followers forge and flood a fake value
		if f > 0 {
			var forged any
			switch algo {
			case "flooding_naive":
				forged = naiveflood.Msg{Value: "FORGED"}
			case "flooding_ack":
				forged = ackflood.Msg{Kind: "FLOOD", Value: "FORGED"}
			case "bracha":
				forged = bracha.Msg{Kind: "ECHO", Value: "FORGED"}
			}
			cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: faulty,
				Adversary: &adversary.ForgeAndFlood{ForgedValue: forged}}
		}
	case "byz_broadcaster": // the broadcaster equivocates, f-1 followers amplify
		if f >= 1 {
			byz := []core.NodeID{ids[0]}
			byz = append(byz, faultyFollowers(ids, f-1)...)
			var corrupt any
			switch algo {
			case "flooding_naive":
				corrupt = naiveflood.Msg{Value: "EQUIVOCATED"}
			case "flooding_ack":
				corrupt = ackflood.Msg{Kind: "FLOOD", Value: "EQUIVOCATED"}
			case "bracha":
				corrupt = bracha.Msg{Kind: "SEND", Value: "EQUIVOCATED"}
			}
			cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: byz,
				Adversary: adversary.Intercept(adversary.Equivocating{CorruptedValue: corrupt, CorruptFraction: 0.5})}
		}
	default:
		panic("campaigns: unknown failure " + failure)
	}
	return cfg
}

// ── Election (cmd/election) ───────────────────────────────────────────────────

var (
	// ElectionAlgorithms: raft_pvcq is Raft with Pre-Vote and CheckQuorum.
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

// fakeLeader is the leader of the forged heartbeats: an ID that names no
// node of any run.
const fakeLeader core.NodeID = 1 << 30

// Election is a run of the election campaign on n nodes, f of them faulty
// (without seed).
func Election(n int, algo, failure string, f int) core.SimConfig {
	nodes := core.Numbered("N", n)
	ids := nodes.All()
	cfg := core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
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
		panic("campaigns: unknown algorithm " + algo)
	}
	faulty := faultyFollowers(ids, f)
	switch failure {
	case "crash_permanent": // f nodes crash at t=1
		cfg.Failures = faults.Crash(faulty, 1)
	case "byz_active": // f Byzantine followers forge and flood a message
		if f > 0 {
			var forged any
			switch algo {
			case "bully":
				forged = bully.Coordinator{}
			case "raft", "raft_pvcq":
				forged = raft.AppendEntries{Term: 999, Leader: fakeLeader}
			}
			cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: faulty,
				Adversary: &adversary.ForgeAndFlood{ForgedValue: forged}}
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
		panic("campaigns: unknown failure " + failure)
	}
	return cfg
}
