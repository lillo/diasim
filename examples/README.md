# Examples

Algorithms implemented with DIASIM, grouped by the problem they solve. Each
example is a Go package with its own README, the package documentation
(`go doc`), and tests that check its specification on its outputs.

| Problem | Example | Algorithm | Faults it tolerates |
|---|---|---|---|
| Broadcast | [`broadcast/naiveflood`](broadcast/naiveflood) | naive flooding | none (the baseline) |
| Broadcast | [`broadcast/ackflood`](broadcast/ackflood) | flooding with acknowledgements and retransmission | crash-recovery, message loss |
| Broadcast | [`broadcast/bracha`](broadcast/bracha) | Bracha's reliable broadcast | up to F Byzantine nodes, n > 3F |
| Leader election | [`election/bully`](election/bully) | Bully (Garcia-Molina) | crash-recovery, in a synchronous system |
| Consensus | [`consensus/raft`](consensus/raft) | Raft, with Pre-Vote and CheckQuorum as options | crash-recovery, partitions, any delays |

## How to read an example

Every README has the same sections:

- **Algorithm** — what it does, in a few lines, and its reference;
- **Specification** — the properties it guarantees, and under which
  assumptions;
- **Outputs and oracles** — what it emits (package `outputs`) and the
  functions that inspect a finished run;
- **Limits** — what it does not guarantee, with the tests that show it;
- **Try it** — the tests to run and a starting point for experiments.

The code follows the same layout: messages, state (`core.NewKey`, and
`core.NewStableKey` for what survives a restart), timers, the three
handlers (`OnStart`, `OnMessage`, `OnTick`), then the oracles.

## Conventions

- Outputs are the observable behaviour: tests and campaigns check them, not
  the internal state.
- What a node must not forget across a crash (what it delivered, voted,
  logged) is on stable storage; everything else is lost on restart.
- Assumptions are stated, and DIASIM lets you break them on purpose: the
  tests include runs outside the assumptions, where the algorithm fails as
  expected.
- Algorithms that never stop by themselves (heartbeats) offer a stop
  condition for `SimConfig.StopWhen` (`raft.Done`, `bully.Done`), and runs
  of them need a horizon (`SimConfig.MaxTime`).

The reference campaigns (`internal/campaigns`, `cmd/broadcast`,
`cmd/election`) measure these examples under crashes and Byzantine faults.
