# DIASIM internals

This guide is for people who want to understand how the simulator works
inside, and to change or extend it. It assumes you know what DIASIM does as a
user: if not, read the [tutorial](../tutorial/README.md) first (lessons 1–4
and 10 are enough), and `go doc ./pkg/core`.

The guide explains *why* the code is shaped the way it is: the invariants it
keeps, the decisions behind its data structures, and where each kind of
change belongs. It names files and identifiers rather than line numbers;
the code is the reference for the details.

## Chapters

1. [Architecture](01-architecture.md) — the packages, their dependencies,
   and the life of a run from `core.New` to the results.
2. [The engine](02-engine.md) — events and their canonical order, the main
   loop, the compute and commit phases, the path of a message.
3. [Nodes, state and outputs](03-nodes-state-outputs.md) — what a node
   holds, variables, timers, crash and restart, outputs and violations.
4. [Randomness](04-randomness.md) — the random streams and why a change in
   one component does not perturb the others.
5. [Failures and the adversary](05-failures-adversary.md) — failure models,
   Byzantine nodes, the adversary's runtime and the threat model.
6. [Trace and replay](06-trace-replay.md) — records, the logger, sinks,
   JSON Lines, the decision record and replay.
7. [Campaigns](07-campaigns.md) — how `pkg/experiment` runs, measures and
   aggregates, and what pydiasim reads.
8. [Performance](08-performance.md) — the memory and time budget of a run,
   the choices made for scale, and how to measure a change.
9. [Extending DIASIM](09-extending.md) — recipes for each extension point,
   and the checklist a change must pass.

## Reading paths

| You want to… | Read |
|---|---|
| understand the simulator as a whole | 1, then 2 |
| write a new delay, loss or failure model | 1, 4, then the recipe in 9 |
| write a new adversary strategy | 5, then the recipe in 9 |
| add a field or a kind of record to the trace | 6, then the recipe in 9 |
| add a topology generator or a measure | 9 |
| change the engine (order of events, phases, a new kind of event) | 2, 3, 6 and 8, all of them |
| make something faster | 8 first |

## The invariants, in one page

Every change must keep these. Each is guarded by tests (chapter 9 says
which).

1. **Determinism.** A run depends only on its configuration and its seed:
   same `SimConfig`, same `Seed` and `Replication`, same trace, byte for
   byte. Nothing in the engine may depend on map iteration order, wall-clock
   time, goroutine scheduling or memory addresses.
2. **Canonical order.** Simultaneous events are processed in an order that
   is a function of the run, not of the engine's internals
   ([chapter 2](02-engine.md#the-canonical-order)).
3. **Compute–commit.** A handler never acts directly: it records actions,
   and the simulator carries them out after it returns. Delays, losses,
   failures and the adversary act only in the commit phase.
4. **Failures are outside the algorithm.** The same algorithm code runs
   with or without crashes, losses or Byzantine nodes; a crashed node runs no
   algorithm code.
5. **Separate random streams.** Each component, and each node, draws from
   its own stream ([chapter 4](04-randomness.md)): adding draws in one place
   does not change the draws anywhere else.
6. **Everything the simulator decides is in the trace.** Delays, failures
   and the choice of Byzantine nodes are recorded, so a run can be replayed
   from its trace ([chapter 6](06-trace-replay.md)).
7. **Refactorings do not change runs.** The golden traces and the reference
   scenarios stay identical unless a change is meant to alter behaviour.
8. **Readable core.** The engine uses standard data structures and
   techniques (`container/heap`, slices, small structs) that a student can
   read; an optimization stays only if it is worth more than 5% in an
   interleaved benchmark ([chapter 8](08-performance.md)).
