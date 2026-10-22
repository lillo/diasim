# DIASIM: A Deterministic Simulator for Distributed Algorithms

DIASIM is a deterministic, discrete-event simulator for distributed algorithms,
written in Go as a library. An algorithm is the code each node runs: handlers
that react to messages and timers. The simulator decides which events happen
and when — message delays, crashes, losses, the adversary — runs the handlers,
and records a trace of everything.

Given the same configuration and the same seed, a run is always the same
execution. Determinism is what everything else rests on: a failing run can be
replayed and debugged, and a measurement becomes a reproducible experiment.

New to DIASIM? Start with the [tutorial](docs/tutorial/README.md): fifteen
lessons that build a broadcast algorithm step by step, break it with crashes
and liars, fix it, and measure it in experiment campaigns.

## Key ideas

- **Discrete events, logical time.** One clock and one event queue; time
  advances only when an event is processed. Simultaneous events are processed
  in a canonical order, so every node sees the same sequence of events in
  every run.
- **Compute–commit.** A handler never acts directly: its sends and timers are
  *intentions*, which the simulator carries out when the handler returns. This
  is where delays, losses, crashes and the adversary act, outside the
  algorithm.
- **Failures are not in the algorithm.** The same code runs unchanged with or
  without crashes, link failures, message loss or Byzantine nodes.
- **Outputs, not state.** A node declares what it delivers, decides or
  recognises; tests, oracles and measures are written on these outputs, so
  they apply to any algorithm that emits them.

## Quick start

Requirements: **Go 1.23** or newer (no dependencies outside the standard
library). To analyse campaigns, and for lessons 13–15 of the tutorial:
**Python 3.10** or newer, with `pip install -e ./pydiasim`.

```bash
git clone https://github.com/lillo/diasim.git
cd diasim
go run ./cmd/example   # guided demos: flooding with and without failures
go test ./...
```

A complete program: naive flooding on a ring of five nodes, one of which
crashes.

```go
package main

import (
	"fmt"
	"os"

	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/faults"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

func main() {
	nodes := core.Numbered("N", 5) // N0 ... N4
	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.Ring(nodes),
		Algorithm: &naiveflood.Algorithm{Initiator: nodes.ID("N0"), Value: "hello"},
		Delay:     &core.SeededDelay{Min: 1, Max: 5},
		Failures:  faults.Crash(nodes.IDs("N2"), 1), // N2 crashes at t=1
		Seed:      42,
		LogOutput: os.Stdout, // print the trace of the run
	})
	sim.Run()
	fmt.Println(core.ByName(sim, outputs.Deliver.Last(sim))) // what each node delivered, by name
}
```

It prints the trace of the run, then `map[N0:hello N1:hello N3:hello
N4:hello]`.

## Documentation

- [The tutorial](docs/tutorial/README.md) — the way in, one idea per lesson.
- The package documentation (`go doc`, or
  [pkg.go.dev](https://pkg.go.dev/github.com/lillo/diasim)) is the reference.
  Start from `go doc ./pkg/core`: it describes the execution model, how to
  write an algorithm, failures and adversaries, traces and replay.
- [The internals](docs/internals/README.md) — the architecture of the
  simulator, for those who want to understand, change or extend it.
- [`examples/README.md`](examples/README.md) — the included algorithms, each
  with its specification, assumptions and limits.
- [`pydiasim/README.md`](pydiasim/README.md) — the analysis of campaigns in
  Python.

## What you can do

**Write an algorithm.** Three handlers, typed state, named timers, declared
outputs ([lessons 1–3](docs/tutorial/01-first-algorithm.md),
`go doc ./pkg/core`):

```go
var got = core.NewStableVar[bool]("got") // survives a crash

func (a *Flood) OnMessage(n *core.Node, m core.Message) {
	if !got.Get(n) {
		got.Set(n, true)
		outputs.Deliver.Emit(n, m.Payload)
		n.Broadcast(m.Payload, m.From) // to every neighbour but the sender
	}
}
```

**Inject failures and adversaries.** Crashes and recoveries, link failures,
message loss, and Byzantine nodes driven by one adversary that coordinates
them, within a threat model — from reliable authenticated channels to
Dolev–Yao ([lessons 4–9](docs/tutorial/04-when-a-node-crashes.md),
`go doc ./pkg/adversary`):

```go
cfg.Failures = faults.CrashRecover(nodes.IDs("N2"), 1, 10)
cfg.Loss = network.Bernoulli{P: 0.1}
cfg.Byzantine = &core.ByzantineConfig{
	FixedByzantineNodes: nodes.IDs("N5", "N6"),
	Adversary:           &adversary.SplitBrain{ /* ... */ },
}
```

**Read, save and replay a run.** The trace is a sequence of typed records,
each with the node event that caused it; it can be saved as JSON Lines, shown
grouped by step (`go run ./cmd/trace run.jsonl`), and replayed: the same
execution again, with a modified algorithm, stopping where it diverges
([lessons 2](docs/tutorial/02-reading-a-trace.md) and
[10](docs/tutorial/10-replaying-a-run.md), `go doc ./pkg/trace`).

**Run experiment campaigns.** A campaign declares what varies and what is
measured; it runs every scenario with independent replications on all cores,
summarises each measure with the statistic that suits it, and writes every
run to disk ([lessons 11–15](docs/tutorial/11-a-campaign.md),
`go doc ./pkg/experiment`):

```go
c := experiment.Campaign{
	Name:       "my-broadcast",
	Parameters: []experiment.Parameter{experiment.Ints("n", 7, 13, 31), experiment.Range("f", 0, 10)},
	Build:      func(s experiment.Scenario) core.SimConfig { return simulation(s.Int("n"), s.Int("f")) },
	Measures:   []experiment.Measure{metrics.AgreementOf(), metrics.Latency(0.95)},
	// ...
}
```

The analysis is done on the runs, in Python:

```python
import pydiasim as ds

runs = ds.load("results/my-broadcast")
ds.threshold(runs, "agreement", over="f", level=0.5)  # where agreement collapses
```

and `python -m pydiasim.report <results>` writes a report with tables and
figures.

## Algorithms included

| Package | Algorithm | Tolerates |
|---|---|---|
| `examples/broadcast/naiveflood` | Naive flooding, forward once, no ACK | nothing (the baseline) |
| `examples/broadcast/ackflood` | Flooding with acknowledgements and retransmission | crash-recovery, message loss, link failures |
| `examples/broadcast/bracha` | Bracha's reliable broadcast | up to F Byzantine processes, n > 3F |
| `examples/election/bully` | Bully leader election (Garcia-Molina) | crash-recovery, synchronous (delays within `MaxDelay`) |
| `examples/consensus/raft` | Raft, after the extended paper (raft.github.io): elections, log replication, no-op entries, stable storage; Pre-Vote and CheckQuorum as options | crash-recovery faults, partitions; safety under any delays |

## Reference campaigns and benchmarks

Two reference campaigns measure the included algorithms under crashes and
Byzantine faults (`internal/campaigns`): **broadcast** (naive flooding,
flooding with ACK, Bracha) and **election** (Bully, Raft, Raft with Pre-Vote
and CheckQuorum). Each runs at two scales: quick by default (n = 31, ten
fixed seeds) and full with `-full` (n ∈ {7, 13, 31, 61}, 100 to 1,000
replications per scenario with sequential stopping, about an hour each on 8
cores).

```bash
go run ./cmd/broadcast             # quick campaign -> results/broadcast-quick/
go run ./cmd/election -full        # full campaign  -> results/election/
python pydiasim/examples/election.py results/election   # thresholds, coverage, paired comparison
python -m pydiasim.report results/election --compare algorithm:raft_pvcq:raft
go run ./cmd/benchmark             # time, events/s and peak memory per scenario -> results/benchmark.csv
```

The measures: for **broadcast**, validity, agreement, totality, latency, time
to the first violation and messages; for **election**, `success` (the
election for Bully, the replication of the client's values for Raft: a
liveness measure) and `safe` (the committed logs of the correct nodes are
consistent). The analysis scripts estimate f*, the number of faults where a
property collapses, to compare with the theoretical threshold ((n−1)/2 for
Raft under crashes, (n−1)/3 for Bracha): a difference is a reason to look
closer, and no difference is evidence, not a proof of correctness.

**Scale.** A run is sequential, one event at a time; a campaign runs its runs
in parallel, one per core. On a sparse random graph (average degree 8), naive
flooding with the trace discarded takes 0.85 s and 0.23 GB with 10⁵ nodes,
and 11 s and 2.1 GB with 10⁶ nodes (8 million events), on an 8-core laptop.
Writing the trace to disk takes about as long as the run: the 23 million
records of the run with 10⁶ nodes make 3.9 GB of JSON Lines, written in
10 s more (190 MB compressed with gzip, in 20 s more).

## Repository layout

```
pkg/core/         the simulator: algorithm API, execution model, failures, trace, replay
pkg/topology/     communication graphs: Ring, Line, FullMesh, Star, Tree, Grid, Torus, Random, custom
pkg/outputs/      the shared vocabulary of outputs: Deliver, Decide, Commit, Leader, ...
pkg/faults/       helpers that build crash schedules
pkg/network/      channel models: message loss
pkg/adversary/    ready-made adversaries and building blocks for new ones
pkg/trace/        JSON Lines traces, a view grouped by step, filters
pkg/metrics/      standard measures on the outputs
pkg/experiment/   experiment campaigns
pkg/stats/        the statistics of a running campaign
examples/         algorithms implemented with DIASIM, and the code of the tutorial
docs/tutorial/    the tutorial
docs/internals/   the architecture, for contributors
internal/         the reference campaigns and the documentation check
cmd/              runnable programs: demos, reference campaigns, benchmark, trace viewer
pydiasim/         Python package to analyse campaigns with pandas
```

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for the workflow, the tests and the
checks a change must pass, and [CONTRIBUTORS.md](CONTRIBUTORS.md) for who
did what.

## Citing

If you use DIASIM in your research, please cite it: see
[CITATION.cff](CITATION.cff) (GitHub shows it as "Cite this repository").

## License

DIASIM is released under the [MIT License](LICENSE).
