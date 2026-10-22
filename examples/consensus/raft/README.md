# Raft

## Algorithm

Raft as specified in *In Search of an Understandable Consensus Algorithm
(Extended Version)* by D. Ongaro and J. Ousterhout
([raft.github.io](https://raft.github.io/)): leader election and log
replication (Figure 2, §5), the no-op entry of a new leader (§8), and, as
options, **Pre-Vote** and **CheckQuorum** (Ongaro's dissertation: Pre-Vote
§9.6, CheckQuorum §6.2, the refusal of votes while a leader is heard §4.2.3),
which keep a partitioned or rejoining server from disrupting the cluster.

One server, the `Initiator`, also acts as the client: it submits `Values` to
the leader it knows and resubmits those not yet committed.

## Specification

With crash-recovery faults, message delays, losses and partitions — under
any delays for safety, with a majority up and timing within bounds for
liveness:

- **Election Safety**: at most one leader per term;
- **Log Matching**, **Leader Completeness**, **State Machine Safety**: no two
  servers apply different values at the same position;
- **liveness**: with a majority of servers up and an election timeout well
  above a round trip (about ten times the maximum delay), the values are
  committed.

`currentTerm`, `votedFor`, the log and `lastApplied` are on stable storage.

## Outputs and oracles

- `outputs.Commit` — every value applied, in log order (no-ops excluded);
  `outputs.Leader` — the recognised leader; `Elected` — the term, when a
  server becomes leader.
- `Committed`, `CurrentLeader`, `LeaderID`, `HasLeader`, `Term`, `Log`,
  `AllCommitted`; `Done` for `SimConfig.StopWhen`.

## Limits

- An election timeout close to the round trip keeps splitting the votes: on
  large clusters no leader is ever elected.
- No Byzantine tolerance: a Byzantine leader gets an invented entry
  committed by some servers and not others
  (`TestByzantineLeaderBreaksSafety`); with Pre-Vote/CheckQuorum, forged
  heartbeats stop elections altogether
  (`TestForgedHeartbeatsFreezePreVote`).

## Try it

```bash
go test ./examples/consensus/raft -v
go run ./cmd/election          # the election campaign: Bully, Raft, Raft + Pre-Vote/CheckQuorum
```

The regression tests are the counterexamples of an audit against the paper:
an even cluster split 2-2, a restart that forgot term and vote, a crash
before commit, a late recovery (`TestEvenClusterSplit`,
`TestRestartKeepsStableState`, `TestNoOpCommitsEarlierTerms`,
`TestLateRecoveryCatchesUp`).
