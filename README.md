# DIASIM: A Deterministic Simulator for Distributed Algorithms

DIASIM is a deterministic, discrete-event simulator for distributed algorithms,
written in Go as a modular library. Distributed algorithms are expressed as
collections of local behaviours reacting to messages and logical-time events;
the simulator orchestrates execution, decides which events occur and when,
injects failures, and records detailed execution traces. This separation of
concerns keeps algorithm code simple and declarative while execution semantics
stay centralized, well-defined, and fully reproducible.

Given the same configuration and the same random seed, a run always produces the
same result. Determinism is the property everything else rests on: it is what
makes debugging tractable and what turns one-off measurements into reproducible
experiments.

New to DIASIM? Start with the [tutorial](docs/tutorial/README.md): thirteen
lessons that build a broadcast algorithm step by step, break it with crashes
and liars, fix it, and measure it in experiment campaigns.

---

## Table of contents

- [Key ideas](#key-ideas)
- [Repository layout](#repository-layout)
- [Requirements & quick start](#requirements--quick-start)
- [Writing an algorithm](#writing-an-algorithm)
- [Configuring a simulation](#configuring-a-simulation)
- [Execution modes: sequential and parallel](#execution-modes-sequential-and-parallel)
- [Failure injection](#failure-injection)
- [Traces, debugging and replay](#traces-debugging-and-replay)
- [Experiment campaigns](#experiment-campaigns)
- [Algorithms included](#algorithms-included)
- [Benchmarks and reproducing the data](#benchmarks-and-reproducing-the-data)
- [Tests](#tests)
- [Design notes](#design-notes)

---

## Key ideas

- **Discrete-event core.** A single logical clock and a global event queue. Time
  advances only when an event is processed; there is no wall-clock time in the
  model. Simultaneous events are processed in a canonical order (see
  [Design notes](#design-notes)) that both engines follow.
- **Compute–commit execution.** An algorithm handler never acts directly: calls
  to `Send` and `SetTimer` only record *intentions* in a private buffer. The
  simulator's commit phase decides, centrally, whether and when each intention
  becomes a real effect. This is what keeps the algorithm interface identical
  across execution modes and what makes failure injection external to the
  algorithms.
- **Separation of algorithm and execution.** An algorithm describes *what* a node
  does when something happens to it; it says nothing about *when* things happen or
  what happens on failure. All of that is the simulator's responsibility.
- **Determinism.** Same configuration + same seed ⇒ same run. The parallel engine
  runs the same execution as the sequential one (see below).

## Repository layout

```
pkg/core/          the simulator core
  algorithm.go     the Algorithm interface
  node.go          Node: the API for algorithm writers (Send, Broadcast, ...)
  state.go         Var[T]: typed state variables
  timer.go         Timer: named timers (Start, Every, Stop, Fired)
  inspect.go       what the simulator knows about nodes, for oracles
  output.go        declared outputs (Once, Sequence, Current), notes, stop requests
  types.go         NodeID, Message, Action
  delay.go         DelayModel; Fixed/PerLink/Seeded delays
  byzantine.go     ByzantineConfig: initial coalition, adversary, budget
  adversary.go     the Adversary interface and its puppets
  control.go       what the adversary sees and does (View, Control, Fate, Budget)
  threat.go        ThreatModel (incl. Dolev-Yao), LossModel
  adversary_runtime.go  the adversary at work (sequential engine)
  simulator.go     SimConfig, New(), failure scheduling
  commit.go        semantics of a node event, shared by both engines
  event.go         events, their canonical order, the event queue
  sequential.go    sequential engine
  parallel.go      CMB-based parallel engine (barrier synchronization)
  lp.go            Logical Process, unbounded inbox, barrier loop
  trace.go         the trace: typed records, sinks, text log
  replay.go        decision record and replay

pkg/topology/      topology graph: Ring, FullMesh, or custom (AddEdge/AddBiEdge)

pkg/outputs/       the shared vocabulary of outputs: Deliver, Decide, Commit, Leader, ...

pkg/adversary/     ready-made adversaries: Silent, Corrupting, Equivocating, ForgeAndFlood,
                   SplitBrain, ChaseLeader, NetEclipse, Replay

pkg/network/       channel models: Bernoulli loss

pkg/experiment/    declarative experiment campaigns: parameters, scenarios, measures, replications
pkg/faults/        helpers that build crash schedules (core.Schedule)
pkg/metrics/       standard measures on the outputs (validity, agreement, latency, first violation, ...)
pkg/stats/         the statistics of a running campaign: Wilson, Kaplan–Meier, quantiles

pkg/trace/         JSON Lines traces, a view grouped by step, filters

examples/          algorithms implemented with DIASIM, by problem (see examples/README.md)
  broadcast/naiveflood/  naive flooding, no fault tolerance (the baseline)
  broadcast/ackflood/    flooding with acknowledgements and retransmission
  broadcast/bracha/      Bracha's reliable broadcast (Byzantine faults)
  election/bully/        Bully leader election (synchronous, crash-recovery)
  consensus/raft/        Raft, with Pre-Vote and CheckQuorum as options
  tutorial/lessonNN/     the code of the tutorial, one program per lesson

docs/tutorial/     the tutorial: from a first algorithm to experiment campaigns

internal/campaigns/ the reference campaigns, with their regression test

pydiasim/          Python package to analyse the results of a campaign with pandas

cmd/               runnable programs
  example/         guided demos of flooding under various failures
  benchmark/       scalability benchmark: sequential vs parallel engine
  broadcast/       reference campaign: naive flooding, flooding with ACK, Bracha
  election/        reference campaign: Bully, Raft, Raft with Pre-Vote/CheckQuorum
  trace/           shows a saved trace grouped by step, with filters
```

## Requirements & quick start

- **Go 1.22** or newer. No external dependencies (standard library only).
- To analyse campaigns (and for lessons 13–15 of the tutorial): **Python
  3.10** or newer, with `pip install -e ./pydiasim` (it installs pandas,
  scipy and statsmodels).

```bash
# clone
git clone https://github.com/lillo/DIASIM.git
cd DIASIM

# run the guided demos (flooding, with and without failures)
go run ./cmd/example

# run the test suite
go test ./...
```

A minimal simulation from Go:

```go
ids := []core.NodeID{"A", "B", "C"}
sim := core.New(core.SimConfig{
    Nodes:     ids,
    Topology:  topology.FullMesh(ids),
    Algorithm: &flooding.Algorithm{Initiator: "A", Value: "hello-world"},
    Delay:     &core.FixedDelay{Min: 1, Max: 1},
    Seed:      42,
    LogLevel:  core.LevelInfo,
})
sim.Run()
```

## Writing an algorithm

An algorithm implements a three-method interface — the entire contract between an
algorithm and the engine:

```go
type Algorithm interface {
    OnStart(n *Node)                // called when a node starts (and restarts after a crash)
    OnMessage(n *Node, msg Message) // called when a message is delivered
    OnTick(n *Node)                 // called when a timer fires
}
```

Inside a handler, a node can only do what a real node in an asynchronous
message-passing system could: know its identity and its neighbours, read and
write its own state, send messages and set timers. Sends and timers are
*intentions*, carried out by the simulator when the handler returns.

```go
n.ID()                          // this node's identifier
n.Neighbors(), n.IsNeighbor(id) // the topology as this node sees it
n.Now()                         // time of the event being handled (ideal clock)

n.Send(to, payload)             // to one neighbour
n.Broadcast(payload, except...) // to every neighbour, minus the listed ones
n.Multicast(payload, to...)     // to the listed nodes

n.SetTimer(delay)               // anonymous timer: OnTick after delay (>= 1)
n.Rand()                        // the node's own random stream (*rand.Rand)
```

**State** is declared once, as typed variables; a misspelt name is a compile
error and no type assertion is needed:

```go
var (
    term  = core.NewVar[int64]("term")
    votes = core.NewVarWith("votes", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
)

term.Set(n, term.Get(n)+1)  // unset variables read as the zero value
votes.Get(n)[from] = true   // NewVarWith: maps and slices updated in place
```

**Timers** with a name can be told apart, reset and stopped. Starting a pending
timer resets it; a stopped or reset timer never fires; a crash cancels every
timer. This is the election timeout of Raft:

```go
var (
    election  = core.NewTimer("election")
    heartbeat = core.NewTimer("heartbeat")
)

func (a *Algorithm) OnTick(n *core.Node) {
    switch {
    case heartbeat.Fired(n): // leader: replicate the log
    case election.Fired(n):  // follower: no leader for a while, run for election
    }
}

election.Start(n, timeout)            // on every message from the leader
election.Stop(n); heartbeat.Every(n, 5) // on becoming leader
```

**Payloads** are immutable once sent: slices and maps inside a payload must not
be modified in place by the sender or the receivers (`CheckPayloadIsolation`
detects violations). A handler reads the payload with a type switch.

**Outputs** are the observable facts a specification talks about: a delivery, a
decision, the leader a node recognises. Declaring them, instead of leaving them
in the state, makes them visible in the trace and to oracles and metrics. An
output is declared once, with the type of its values and how the simulator
treats them:

```go
var token = core.NewOutput[int]("token", core.Current) // the value now; may change
// core.Once: at most once per instance (a second emission is a VIOLATION)
// core.Sequence: the i-th value is position i of a sequence

token.Emit(n, 3)              // in a handler
token.EmitFor(n, "ring2", 3)  // one of several instances
```

The common outputs are declared in package `outputs`, so that examples,
oracles and metrics agree on them: `outputs.Deliver` and `outputs.Decide`
(once), `outputs.Commit` (sequence), `outputs.Leader`, `Parent`, `Role`,
`Estimate`, `InCS` (current value).

```go
outputs.Deliver.Emit(n, v)
outputs.Leader.Emit(n, id)

n.Note("votes=%d", k)   // a note in the trace, instead of fmt.Println
n.RequestStop()         // with SimConfig.StopOnRequest
```

What a node cannot know — whether it is crashed or Byzantine, the event queue,
another node's state — is not on the node. **Oracles** that check a run read it
from the simulator, with the same state variables the algorithm uses:

```go
sim.Inspect(id)        // read-only view: term.Get(sim.Inspect(id))
sim.IsCrashed(id), sim.IsByzantine(id), sim.IsCorrect(id), sim.RestartCount(id)
outputs.Leader.Last(sim), outputs.Commit.Values(sim, id), sim.Emissions(id), sim.Violations()
```

## Configuring a simulation

Everything is set through `SimConfig`:

| Field | Meaning |
|---|---|
| `Nodes` | list of node IDs |
| `Topology` | any `TopologyReader` (`topology.Ring`, `topology.FullMesh`, or a custom `Graph`) |
| `Algorithm` | the algorithm every node runs |
| `Delay` | message-delay model (see below); defaults to `FixedDelay{1,1}` |
| `Seed` | the seed: every random choice of the run derives from it (and from `Replication`) |
| `Replication` | the number of an independent repetition: keep `Seed`, vary this |
| `Failures` | the failure model: a `core.Schedule` of outages, or a random model such as `core.FailureConfig` (optional) |
| `Byzantine` | Byzantine node set + adversary (optional) |
| `Mode` | `ModeSequential` (default) or `ModeParallel` |
| `BatchSize` | events computed together per timestamp (sequential engine) |
| `MaxTime` | horizon: events after this logical time are not processed (both engines) |
| `StopOnRequest`, `StopWhen` | end the run when every live node called `RequestStop`, or when a predicate holds |
| `Marks` | phase markers (start of an attack, ...) recorded in the trace |
| `Trace`, `DiscardTrace` | further trace destinations (e.g. a JSON Lines file); do not keep the trace in memory |
| `Replay` | take the simulator's decisions from a recorded run |
| `CheckPayloadIsolation` | debug check that payloads are not modified after sending |
| `LogLevel` | `LevelDebug`, `LevelInfo`, `LevelWarn` |
| `LogOutput` | where the streamed trace goes (`os.Stdout`, a file, `io.Discard`, …) |

**Delay models**:

- `FixedDelay{Min, Max}` — one value, drawn at the start, applied to every message.
- `PerLinkDelay{Min, Max}` — one value per directed edge, drawn at the start.
- `SeededDelay{Min, Max}` — a fresh draw for every message, from the sender's
  stream. A custom random model implements `core.RandomDelay`.

**Random streams.** Every random choice draws from a stream of its own,
derived from (`Seed`, `Replication`, component, node) with a mixing function:
one stream per sending node for delays, one for the failure schedule, one for
the choice of Byzantine nodes, one per Byzantine node for the adversary, one
per node for `n.Rand()`. A component that draws more or fewer numbers does not
change the others' choices, nearby seeds give unrelated streams, and each node
draws in its own order, so the two engines make the same choices.

`Run()` drives the whole simulation to completion and returns the number of
steps processed. The full trace is retrievable in memory via `sim.Logger().Entries()`,
which is how the verification helpers inspect a run without parsing text.

## Execution modes: sequential and parallel

The **sequential** engine is the default: a single thread, one event at a time,
in compute–commit order. It is the right choice for correctness work and for
algorithms whose per-event work is light.

The **parallel** engine (`Mode: core.ModeParallel`) runs each node as a *Logical
Process* on its own goroutine, using conservative, barrier-synchronized parallel
discrete-event simulation (the Chandy–Misra–Bryant discipline). Both engines
share the semantics of a node event (`commit.go`) and the order of simultaneous
events, and every node draws from its own random streams, so each node sees
the same sequence of events: the two engines run **the same execution** — same
trace, same final state — with every delay model and with Byzantine adversaries
(`TestEnginesEquivalent`). Only the order in which the log lines of different
processes are written differs.

With lookahead 1 the barrier synchronizes every time unit, and a correct barrier
leaves little room for parallelism: on flooding and on Raft, from 5 to 1000
nodes, the parallel engine is currently no faster than the sequential one (0.8
to 1.05 times its speed). See `cmd/benchmark`.

## Failure injection

Failures are injected entirely at commit time, outside the algorithms — the same
algorithm runs unchanged with or without them. Three classes:

- **Crash** (permanent or temporary). A crashed node produces and receives
  nothing. Recovery is modelled as a *clean restart*: state is wiped and `OnStart`
  runs again, so a recovered node re-learns everything through the protocol.
- **Link failure** (directional). Messages on a failed `(from, to)` edge are
  dropped for the duration; the underlying topology is never modified.
- **Byzantine.** One adversary governs every corrupted node — its puppets —
  with a shared memory, so a coalition coordinates; see below.
- **Lossy links.** `SimConfig.Loss` (e.g. `network.Bernoulli{P: 0.1}`).

Failures can be scheduled deterministically (a `core.Schedule` of outages,
each a node or a link down from `At` to `Until`, as many per node as needed;
`Byzantine.FixedByzantineNodes`) or probabilistically (`FailureConfig`,
`Byzantine.ByzantineNodeRate`); the seeded RNG keeps even the probabilistic
schedules reproducible.

## Adversaries

The events of a corrupted node go to the adversary, not to the algorithm. The
adversary drives the node as a *puppet*: `p.Honest()` runs the correct
algorithm and returns its actions without performing them, `p.Perform`,
`p.Send` act as the node. One adversary governs all puppets, so a coalition
shares memory and decisions:

```go
type Adversary interface {
    Start(ctl Control)                    // before the run
    OnEvent(p *Puppet, ev Event)          // every event of a corrupted node
    OnSend(ctl Control, m InFlight) Fate  // every message, when sent (rushing)
    OnInstant(ctl Control)                // after every instant: adaptive decisions
}
```

`Control` gives a view of the run (state and outputs of the nodes, what is in
flight, what the adversary knows) and actions within a `Budget`: `Corrupt`
(adaptive, possibly with a delay), `Release` (mobile adversary), `Crash`,
`Slow` (slow node, effect of a DoS), `Inject`, `Redeliver`. A `Fate` drops,
delays, duplicates, redirects or replaces a message.

What the adversary may do to the messages of correct nodes is the
**threat model** (`SimConfig.Threat`): `Drop`, `Forge`, `Tamper`, `Replay`,
`Opaque` (confidential channels) and `Knowledge` (`Full` or `Observed`). The
zero value is the standard BFT model (reliable, authenticated channels);
`core.DolevYao()` is the Dolev-Yao attacker. Actions the model or the budget
does not allow are refused and recorded. The trace keeps the ground truth —
forged, tampered, replayed or duplicated deliveries are marked — so
authenticity can be checked on it.

Ready-made adversaries in `pkg/adversary`:

| Adversary | Attack |
|---|---|
| `Intercept(Silent{})`, `Corrupting`, `Equivocating` | per-node rewriting of sends |
| `ForgeAndFlood` | the corrupted nodes send a forged message to all, at most once per unit of time |
| `SplitBrain` | coordinated equivocation: the whole coalition tells one half of the correct nodes one thing, the other half another |
| `ChaseLeader` | corrupts every node that becomes leader, within the budget |
| `NetEclipse` | owns the victim's links: it talks only to puppets (needs `Drop`) |
| `Replay` | delivers again the messages it sees (needs `Replay`) |

Global adversaries run in the sequential engine; the parallel engine accepts
only local ones (`core.LocalAdversary`, e.g. `adversary.Intercept`).

## Traces, debugging and replay

The trace is a sequence of typed records (`core.Record`): every send, delivery,
drop, timer, failure, output and note, with its time and node. Every message
has an ID (`N3#7`: the 7th message N3 sent), and every record says which node
event caused it. The trace is kept in memory (`sim.Logger().Records()`, or
`Entries()` as text), printed at `LogLevel` to `LogOutput`, and sent to any
sink in `SimConfig.Trace`, such as a JSON Lines file:

```go
f, _ := os.Create("run.jsonl")
w := trace.NewJSONWriter(f)
sim := core.New(core.SimConfig{ /* ... */ Trace: []core.Sink{w}})
sim.Run()
w.Close()
```

`go run ./cmd/trace run.jsonl` shows it grouped by step — each event with
everything it caused — and filters it by node, message, time window or level:

```
t=15    N0    timer election fires
              send N0#3 → N3  VoteReq(cand=N0,term=1)  arrives t=18
              ...
t=19    N0    ← N3#1 from N3  VoteResp(voter=N3,term=1,ok=true)
              output leader = N0
t=20    N4    ✗ CRASH
t=21    N4    ✗ N0#12 from N0 dropped: node crashed
```

**Replay.** The trace also records every decision the simulator makes on its
own: the delay of each message, the failure schedule, the Byzantine nodes.
`core.DecisionsFrom(records)` extracts them (also from a JSON file), and
`SimConfig.Replay` runs again *the same execution* — with another seed,
another delay model, in the other engine, or with a modified algorithm. If the
algorithm no longer sends the recorded messages, the run stops and
`sim.Divergence()` says where. The Byzantine adversary's choices are not yet
replayed.

## Experiment campaigns

A student develops an algorithm with a single simulation — `core.New`, `Run`,
the trace — and, once it works, builds a campaign on top of it with package
`experiment`. The campaign is *declared*: what varies (the parameters) and what
is measured. A scenario is a choice of one value for every parameter; the
runner builds the simulator of every run, runs every scenario with independent
replications on all cores, summarises each measure with the right statistic
and writes every run to disk. The analysis is then done on the runs, in
Python, with `pydiasim`.

```go
c := experiment.Campaign{
    Name:       "my-broadcast",
    Seed:       42, // replications vary Replication under this seed
    Parameters: []experiment.Parameter{experiment.Ints("n", 7, 13, 31), experiment.Range("f", 0, 10)},
    Skip:       func(s experiment.Scenario) bool { return s.Int("f") > s.Int("n")/3 },
    Build:      func(s experiment.Scenario) core.SimConfig { return simulation(s.Int("n"), s.Int("f")) },
    Measures: []experiment.Measure{
        metrics.AgreementOf(),                       // proportion -> Wilson interval
        metrics.Latency(0.95),                       // time, censored -> Kaplan–Meier
        metrics.FirstBroadcastViolation("N0", "v"),  // time to the first safety violation
        experiment.Messages(),                       // count -> mean with interval
    },
    Replications: experiment.Replications{Min: 100, Max: 1000, HalfWidth: 0.05},
}
res, _ := c.Run(experiment.Options{Out: "results/my-broadcast"})
res.Print(os.Stdout)

sim := c.One(experiment.Scenario{"n": 31, "f": 10}, 37) // reopen one run, with its trace
```

- **Build** is the simulation the student already wrote, now a function of the
  scenario. To compare variants, make them parameters and read their values in
  `Build`: a string parameter selects with a `switch`, a numeric one goes into
  a field of the configuration.
- **Build is called once per run**, so everything with state — algorithm,
  adversary, delay model — is new for every run and never shared, since runs
  execute in parallel. The results do not depend on the number of workers.
- **Replications** vary `Replication` with the same `Seed`, so the same replica
  of two variants sees the same random choices, and the variants can be
  compared run by run. `experiment.Seeds(...)` reproduces campaigns run with
  explicit seeds.
- **Results**: `runs.jsonl` (one record per run), `summary.csv`, `summary.md`,
  `campaign.json` (the declaration and the code version).

The reference campaigns of DIASIM are declared this way (`internal/campaigns`,
see below).

**Analysis.** `pydiasim` reads `runs.jsonl` and `campaign.json` into a pandas
DataFrame, one row per run, and has helpers for the common analyses; the
statistics come from statsmodels and scipy:

```python
import pydiasim as ds

runs = ds.load("results/my-broadcast")
ds.threshold(runs, "agreement", over="f", level=0.5)   # f*, from the Wilson intervals
ds.coverage(runs, "agreement", over="f")              # the runs with faults, pooled
ds.compare(runs, "agreement", "algorithm", "a", "b")  # paired: McNemar or Wilcoxon
```

Anything else is pandas on the same DataFrame; the analysis reads only the
files of the campaign, so it can change without running anything again. See
`pydiasim/README.md`.

## Algorithms included

| Package | Algorithm | Tolerates |
|---|---|---|
| `examples/broadcast/naiveflood` | Naive flooding, forward once, no ACK | nothing (the baseline) |
| `examples/broadcast/ackflood` | Flooding with acknowledgements and retransmission | crash-recovery, message loss, link failures |
| `examples/broadcast/bracha` | Bracha's reliable broadcast | up to F Byzantine processes, n > 3F |
| `examples/election/bully` | Bully leader election (Garcia-Molina) | crash-recovery, synchronous (delays within `MaxDelay`) |
| `examples/consensus/raft` | Raft, after the extended paper (raft.github.io): elections, log replication, no-op entries, stable storage; Pre-Vote and CheckQuorum as options | crash-recovery faults, partitions; safety under any delays |

Each example has a README (algorithm, specification, outputs, limits) and
tests of its specification on its outputs; `examples/README.md` is the
index.

## Reference campaigns and benchmarks

Two reference campaigns measure the included algorithms under crashes and
Byzantine faults (`internal/campaigns`): **broadcast** (naive flooding,
flooding with ACK, Bracha) and **election** (Bully, Raft, Raft with Pre-Vote
and CheckQuorum). Each has one declaration at two scales: quick by default (n
= 31, ten fixed seeds) and full with `-full` (n ∈ {7, 13, 31, 61}, 100 to
1,000 independent replications per point with sequential stopping, about an
hour each on 8 cores). Both write `runs.jsonl`, `summary.csv`, `summary.md`
and `campaign.json` into `results/`.

```bash
go run ./cmd/broadcast             # quick campaign -> results/broadcast-quick/
go run ./cmd/election -full        # full campaign  -> results/election/
python pydiasim/examples/election.py results/election   # thresholds, coverage, paired comparison
go run ./cmd/benchmark             # sequential vs parallel engine -> results/benchmark.csv
```

What the measures mean:

- every run has a horizon in simulated time (1000 for the elections, 300 for
  the broadcasts); a run that reaches its goal ends earlier (`StopWhen`);
- **broadcast**: validity (every correct node delivered the broadcaster's
  value, when the broadcaster is correct), agreement, totality, latency, time
  to the first violation, messages;
- **election**: `success` is each algorithm's goal within the horizon — the
  election for Bully, the replication of the client's values for Raft. It is
  a liveness measure: safety is `safe` (the committed logs of the correct
  nodes are consistent), to be read with it;
- **analysis** (`pydiasim/examples/broadcast.py`, `election.py`): f* at
  0.5 is where a property collapses, comparable with
  the theoretical threshold ((n−1)/2 for Raft under crashes, (n−1)/3 for
  Bracha); f* at 0.95 is up to where it holds reliably within the horizon.
  Coverage pools the runs with faults; the paired comparison sets Raft with
  Pre-Vote and CheckQuorum against plain Raft on the same replicas.

The benchmark reports the median wall time over the repetitions and the
speedup `median(sequential) / median(parallel)`.

## Tests

```bash
go test ./...
```

- `pkg/core/golden_test.go` — **golden regression tests**: every example, on
  ring and full mesh, in five failure scenarios, in both engines; the complete
  trace and the final state of every node are compared with
  `pkg/core/testdata/golden`. A refactoring must leave them unchanged; an
  intended change of behaviour regenerates them
  (`go test ./pkg/core -run TestGolden -update`) and the diff is reviewed.
  `TestEnginesEquivalent` checks that the two engines run the same execution.
- `pkg/core_test/semantics_test.go` — execution semantics: event order, crashed
  nodes run no code, clean restart, horizon, payload isolation.
- `pkg/core_test/api_test.go` — the API for algorithm writers (state variables,
  Broadcast/Multicast, timers, outputs, notes, stop conditions, marks, the
  simulator's view).
- `pkg/core/replay_test.go` — replay reproduces a run in both engines, also
  from a JSON file, and detects divergences. `TestOutputsMatchState` checks
  the examples' outputs against their state.
- `pkg/trace/trace_test.go` — JSON round trip, the grouped view, filters.
- `pkg/core_test/adversary_test.go`, `pkg/adversary/strategies_test.go` — the
  adversary API, the threat model, the budget, and the strategies on real
  algorithms (e.g. `SplitBrain` breaks Bracha's agreement exactly when the
  coalition reaches a third of the nodes).
- `pkg/stats`, `pkg/experiment`, `pkg/metrics` — statistics against published
  reference values; the campaign runner (design, determinism across workers,
  sequential stopping, reopening a run); the measures.
- `pydiasim/tests` (`pytest`) — loading the runs, the analyses, and the same
  intervals as the Go campaign on the runs of lesson 15.
- `internal/campaigns` — **regression on the reference scenarios**: 252 runs
  of the two campaigns, compared by trace fingerprint (`go test
  ./internal/campaigns`; regenerate with `-update` only for intended changes).
- `examples/*/*/*_test.go` — each example's specification on its outputs,
  inside and outside its assumptions; `pkg/core_test/parallel_test.go`,
  `pkg/core_test/byzantine_test.go` — examples under failures.

## Design notes

- **Event ordering.** Events are processed by time. Simultaneous events come in
  a canonical order: first those the simulator schedules itself (start,
  failures, recoveries), in creation order; then those created by nodes,
  earlier-created first, then by creating node ID, then in that node's creation
  order. Every quantity in the key is known to both engines.
- **The inbox** connecting two Logical Processes is a mutex-protected, *unbounded*
  queue, so a sender never blocks — important for high-fan-out algorithms like a
  Raft leader messaging every follower within one barrier cycle.
- **Timers** are logical-time only; a delay below one is clamped to one, so time
  always strictly advances. A named timer has a generation per node: starting or
  stopping it changes the generation, and a timer event fires only if it carries
  the current one. A node's restart count plays the same role across crashes.
- **The logger** is safe to call from multiple goroutines: every Logical Process
  writes to the same shared logger under the parallel engine.
```