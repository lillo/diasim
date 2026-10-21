# 1. Architecture

DIASIM is a Go library with no dependencies outside the standard library,
plus a Python package for the analysis of campaigns. Everything that runs a
simulation is in `pkg/core`; every other package is built on its public API.

## The packages

```
                        ┌──────────────────────────────┐
  algorithms            │ examples/…  (naiveflood,     │
  (users' code)         │ ackflood, bracha, bully,     │
                        │ raft, tutorial/lessonNN)     │
                        └──────────────┬───────────────┘
                                       │ uses
  ┌───────────── building blocks ──────┼──────────────────────────────┐
  │ pkg/topology  pkg/faults  pkg/network  pkg/outputs  pkg/adversary │
  │ (graphs)      (crash      (loss        (shared      (strategies)  │
  │               schedules)  models)      outputs)                   │
  └────────────────────────────────────┬──────────────────────────────┘
                                       │ implement interfaces of
                        ┌──────────────▼───────────────┐
  the simulator         │ pkg/core                     │
                        │ engine, nodes, state, timers,│
                        │ failures, adversary runtime, │
                        │ trace records, replay        │
                        └──────────────┬───────────────┘
                                       │ read by
  ┌────────────────────────────────────┼──────────────────────────────┐
  │ pkg/trace (JSON Lines, step view)   pkg/experiment (campaigns)    │
  │                                     pkg/metrics (measures)        │
  │                                     pkg/stats (statistics)        │
  └────────────────────────────────────┬──────────────────────────────┘
                                       │ files
                        ┌──────────────▼───────────────┐
  analysis              │ pydiasim (Python, pandas)    │
                        └──────────────────────────────┘
```

The dependencies between the Go packages, exactly:

| Package | Imports (inside DIASIM) | Role |
|---|---|---|
| `pkg/core` | — | the simulator |
| `pkg/stats` | — | intervals, sequential stopping, survival: pure statistics |
| `pkg/topology`, `pkg/faults`, `pkg/network`, `pkg/outputs`, `pkg/trace` | `core` | implementations of core's interfaces, or readers of its records |
| `pkg/adversary` | `core`, `outputs` | strategies for `core.Adversary` |
| `pkg/experiment` | `core`, `stats` | campaigns of runs |
| `pkg/metrics` | `core`, `experiment`, `outputs` | standard measures on outputs |
| `internal/bench`, `internal/campaigns` | examples and packages | benchmark scenarios, reference campaigns |
| `cmd/*` | `internal/*`, packages | runnable programs |

Two rules keep this shape:

- **`pkg/core` imports nothing of DIASIM.** It defines the interfaces that
  the other packages implement — `TopologyReader`, `DelayModel`,
  `FailureModel`, `LossModel`, `Adversary`, `Sink` — and knows no concrete
  topology, strategy or file format. A new topology or loss model never
  touches the core.
- **The core does not know about campaigns.** A campaign is many
  independent `core.Simulator`s; `pkg/experiment` builds them, runs them and
  reads them through the public API (`Inspect`, `Emissions`, `Count`, …).

## Inside `pkg/core`

The files of the package, by concern:

| Concern | Files | Main types |
|---|---|---|
| configuration and entry point | `simulator.go`, `validate.go` | `SimConfig`, `Simulator` |
| the API of algorithms | `algorithm.go`, `node.go`, `state.go`, `timer.go`, `output.go`, `types.go` | `Algorithm`, `Node`, `Var`, `Timer`, `Output`, `Message`, `Action` |
| node identity | `nodes.go` | `NodeID`, `Nodes`, `Describer` |
| the engine | `event.go`, `sequential.go`, `commit.go` | `event`, `eventQueue`, `handlers`, `committer` |
| models | `delay.go`, `failures.go`, `threat.go`, `byzantine.go` | `DelayModel`, `FailureModel`, `Outage`, `ThreatModel` |
| the adversary | `adversary.go`, `control.go`, `adversary_runtime.go` | `Adversary`, `Puppet`, `Control`, `advRuntime` |
| randomness | `streams.go` | `streams`, `Rand` |
| trace and replay | `trace.go`, `replay.go` | `Record`, `Kind`, `Logger`, `Decisions` |
| reading a run | `inspect.go` | `NodeView` |

Exported identifiers are the API for algorithms and experimenters;
lowercase ones are the engine. The engine's types (`event`, `handlers`,
`committer`, `advRuntime`, `replayer`) are deliberately unexported, so they
can change without breaking users.

## The life of a run

```
core.New(cfg)                         sim.Run()                       after the run
─────────────                         ─────────                       ─────────────
Validate the configuration            loop over instants:             Inspect(id)   state
derive the random streams               pop the events of the instant Emissions(id) outputs
resolve static delays                   compute: run the handlers     Violations()
create the nodes (by ID)                commit: carry out actions     Count(kind)   counters
record RUN in the trace                 adversary.OnInstant           Logger()      trace
queue a start event per node            stop conditions               EndReason()
queue failures (or replay them)       until no event, horizon or stop
choose the Byzantine nodes
queue the marks
```

1. **`New`** (`simulator.go`) validates the configuration
   (`SimConfig.Validate`; an invalid one panics with the error, which wraps
   `ErrConfig`), derives the random streams from `Seed` and `Replication`,
   creates one `Node` per ID, and queues the events the simulator schedules
   itself: a start event for every node, the crashes and recoveries of the
   failure model, the marks. With `SimConfig.Replay`, failures and
   Byzantine nodes come from the recorded run instead.
2. **`Run`** (`sequential.go`) processes events until none is left, the
   horizon (`MaxTime`) is passed, or a stop condition holds
   ([chapter 2](02-engine.md)).
3. **After the run**, everything is read through the `Simulator`: node
   state (`Inspect` with the algorithm's `Var`s), outputs, violations,
   counters and the trace. Tests, oracles and measures use only these.

A `Simulator` is not safe for concurrent use and runs once. Parallelism is
across runs: a campaign runs many simulators, one per goroutine
([chapter 7](07-campaigns.md)). The only state shared between simulators is
the registry that numbers state variables, which is guarded by a mutex
([chapter 3](03-nodes-state-outputs.md#variables)).

## Node identity

Users name nodes; the simulator works with integer IDs. `Nodes` (built with
`NewNodes` or `Numbered`) is the table between the two: IDs are 1-based and
dense (`1 … Len()`), and the zero value `NoNode` means "no node", so that an
unset field or a missing map entry is never mistaken for a real node.

Code outside the core must treat a `NodeID` as opaque: it may be compared and
used as a key, but its value carries no meaning. Positions are asked of the
table (`Nodes.Index`, `Nodes.At`); names are asked with `Nodes.Name`, and the
trace prints values that contain IDs by name (`Nodes.Sprint`, or the
`Describer` interface of a payload).

Names matter in two other places: random streams are keyed by node *name*
([chapter 4](04-randomness.md)), and the JSON trace stores names, rebuilding
the table from the first record when read back
([chapter 6](06-trace-replay.md)).
