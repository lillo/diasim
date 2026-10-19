# Bully leader election

## Algorithm

The highest-priority process that is alive becomes the leader (H.
Garcia-Molina, *Elections in a Distributed Computing System*, IEEE
Transactions on Computers C-31(1), 1982; Coulouris et al., *Distributed
Systems*, §15.3). Priority is the position in `Algorithm.Cluster`.

- A process starts an election by sending ELECTION to every higher process;
  if none answers within T it becomes leader and sends COORDINATOR to all;
  if one answers, it waits T′ for a COORDINATOR, then starts again.
- A process answers ELECTION from a lower one and starts its own election;
  a process that receives COORDINATOR or a heartbeat from a lower one
  "bullies" it with an election.
- The leader sends a heartbeat every H; a process that hears nothing for L
  starts an election, as does a process that starts or restarts.

## Specification

In a **synchronous** system — every message delivered within `MaxDelay` —
with crash-recovery faults on a full mesh:

- eventually every correct process recognises the highest correct process
  as leader;
- at most one leader at a time once the elections settle.

The timeouts follow from `MaxDelay`: T = 2·MaxDelay + 1, T′ = T + 2·MaxDelay,
H = MaxDelay, L = H + MaxDelay + 1.

## Outputs and oracles

- `outputs.Leader` — the leader a process recognises (`core.NoNode` when none).
- `Leader`, `Leaders`, `HighestCorrect`, `Elected`; `Done` for
  `SimConfig.StopWhen` (the leader never stops its heartbeats).

## Limits

- Beyond the synchrony bound two processes may lead at once
  (`TestSynchronyAssumption` slows one link four times beyond it).
- No Byzantine tolerance: a process that claims to be coordinator triggers
  elections without end (see the election campaign, `cmd/election`).
- It elects, it does not replicate: for replication see
  [`consensus/raft`](../../consensus/raft).

## Try it

```bash
go test ./examples/election/bully -v
```
