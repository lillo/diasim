// Package outputs is the shared vocabulary of outputs: the observable facts
// that the specifications of the classic distributed algorithms talk about.
// The core knows only how to treat an output (core.Once, core.Sequence,
// core.Current); this package gives the common ones a name, so that
// examples, bootcamp projects, oracles and metrics agree on them — a metric
// of election time works for every algorithm that emits Leader.
//
//	outputs.Deliver.Emit(n, v)      // in a broadcast algorithm
//	outputs.Leader.Emit(n, id)      // in an election algorithm
//	outputs.Leader.Last(sim)        // in an oracle
//
// An algorithm whose outputs are not here declares its own with
// core.NewOutput.
package outputs

import "diasim/pkg/core"

var (
	// Deliver: the node delivers a message (broadcast: flooding, Bracha,
	// gossip, multicast). Once per instance: a second delivery breaks
	// integrity. Metrics: delivery time, validity, agreement.
	Deliver = core.NewOutput[any]("deliver", core.Once)

	// Decide: the node decides a value (consensus, Byzantine agreement).
	// Once per instance. Metrics: agreement, validity, decision time.
	Decide = core.NewOutput[any]("decide", core.Once)

	// Commit: the node commits the next entry of a replicated log (Raft,
	// replication). A sequence. Metrics: consistent prefixes across nodes,
	// commit latency.
	Commit = core.NewOutput[any]("commit", core.Sequence)

	// Leader: the leader the node currently recognises (election: Bully,
	// Raft, LeLann, Chang–Roberts). Metrics: uniqueness over time,
	// election time, time without a leader.
	Leader = core.NewOutput[core.NodeID]("leader", core.Current)

	// Parent: the node's parent in a spanning tree (BFS, DFS, echo).
	// Metrics: validity of the tree, stabilization time.
	Parent = core.NewOutput[core.NodeID]("parent", core.Current)

	// Role: the node's role in a decomposition (colour, MIS membership,
	// cluster head, vertex cover). Metrics: validity, number of changes.
	Role = core.NewOutput[string]("role", core.Current)

	// Estimate: the node's current estimate of a numeric quantity
	// (aggregation, clock synchronization). Metrics: error, convergence.
	Estimate = core.NewOutput[float64]("estimate", core.Current)

	// InCS: whether the node is in the critical section (mutual exclusion).
	// Metrics: safety (at most one node inside), waiting time, fairness.
	InCS = core.NewOutput[bool]("in_cs", core.Current)
)
