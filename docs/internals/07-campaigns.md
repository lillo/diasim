# 7. Campaigns

A campaign (`pkg/experiment`) runs many independent simulations — every
scenario of a design, several replications each — measures each run, and
aggregates the measures with the statistic that suits them. It is built
entirely on the public API of `pkg/core`.

## The pieces

| Type | File | What it is |
|---|---|---|
| `Campaign` | `campaign.go` | the declaration: parameters, `Build`, measures, replications, seed |
| `Parameter`, `Scenario` | `campaign.go` | the factors of the design; one combination of their values |
| `Replications` | `campaign.go` | how many runs per scenario, and when to stop adding them |
| `Measure`, `Run`, `Obs` | `measure.go` | what is observed on a finished run, and how it is aggregated (`Kind`) |
| `Results`, `Cell`, `Stat` | `results.go` | aggregated results, and the files written |
| measures | `pkg/metrics` | standard measures on outputs (agreement, latency, …) |
| statistics | `pkg/stats` | Wilson intervals, t intervals and quantiles, Kaplan–Meier, the stopping rule |

## How `Campaign.Run` works

```
validate: Build set, measure names unique, every scenario's config valid
          and with a horizon (MaxTime)
enumerate the scenarios (last parameter varies fastest), minus Skip
round 0: Min replicas of every scenario
round k: more replicas only for the scenarios where some proportion's
         Wilson interval is still wider than ±HalfWidth (up to Max)
each round: tasks in replica-major order → a pool of workers (one per core)
            each task: Build(scenario) → set Seed/Replication → core.New → Run
                       → evaluate every measure on the finished Run
sort the runs by (scenario, replica) → aggregate per scenario → write files
```

Points that keep campaigns correct and reproducible:

- **`Build` is called once per run**, and must return fresh values of
  everything with state (algorithm, adversary, delay model): runs execute in
  parallel goroutines and must share nothing.
- **Seeds.** By default every replica `r` runs with the campaign's `Seed`
  and `Replication = r`: replica `r` of two scenarios sees the same random
  choices for the components the scenarios share, which makes paired
  comparisons valid ([chapter 4](04-randomness.md)). With explicit `Seeds`,
  each replica has its own seed and replication 0.
- **Results do not depend on scheduling.** Each run writes its record into
  its own slot of the round's slice; the runs are sorted by scenario and
  replica before aggregation and writing, so the files are the same with
  one worker or many.
- **Every run needs a horizon.** A campaign cannot afford a run that never
  ends; `Run` refuses a scenario whose configuration has no `MaxTime`.
- **Runs discard their traces** (`DiscardTrace`, no text output): measures
  read outputs, state and counters, not the trace. `Campaign.One` runs a
  single replica again, with its trace, to debug it.

## Measures and aggregation

A `Measure` has a name, a `Kind` and an `Eval` function on a finished `Run`
(the simulator, its configuration, the scenario, the replica). The kind
decides the statistic:

| Kind | Observation per run | Aggregate |
|---|---|---|
| `Proportion` | 1 or 0 | proportion with a Wilson interval; drives sequential stopping |
| `Value`, `Count` | a number | mean with a t interval, quantiles |
| `Time` | the time of an event, possibly censored (not reached by the end) | Kaplan–Meier median and quantiles |

An observation can be `Missing` (the measure does not apply to that run, e.g.
validity when the broadcaster is Byzantine); it is left out of the
aggregate, not counted as a failure.

## The files, and pydiasim

With `Options.Out`, `Run` writes:

| File | Content | Read by |
|---|---|---|
| `runs.jsonl` | one line per run: scenario, replica, seed, replication, steps, end, end reason, the observation of every measure | pydiasim |
| `campaign.json` | the declaration: name, seed, parameters and their values, measures and their kinds, replications, code revision and Go version | pydiasim |
| `summary.csv`, `summary.md` | the aggregates per scenario | people |

`runs.jsonl` and `campaign.json` are the contract with the Python package
(`pydiasim/src/pydiasim/_load.py`): field names and types in
`RunRecord`, `Obs` and `WriteCampaign` must not change without changing the
loader and its tests (`pydiasim/tests`). The analysis — thresholds, coverage,
paired comparisons, reports — is done in Python, on the runs, not in Go.
