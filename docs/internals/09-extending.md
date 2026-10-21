# 9. Extending DIASIM

Most extensions do not touch the core: they implement one of its interfaces
in another package. This chapter gives a recipe for each extension point,
then the checklist every change must pass.

## Extension points outside the core

### A topology

Implement `core.TopologyReader` (`Degree`, `Neighbor`, `HasEdge`), or build
a `*topology.Graph`. A generator goes in `pkg/topology/generators.go`:

- take a `core.Nodes` and use its order (`nodes.All()`, `Index`, `At`) —
  never assume an ID equals a position;
- links go both ways unless the topology is meant to be directed
  (`AddBiEdge`);
- the neighbour order is part of the configuration (it is the order of
  `Broadcast`): build it deterministically, and draw any randomness from a
  seeded generator the caller controls (`Random` takes a `Seed` option);
- options use the functional-options idiom (`RandomOption`).

Test it in `pkg/topology/topology_test.go`: degrees, symmetry, edge cases
(0, 1, 2 nodes).

### A delay model

Implement `core.DelayModel` (`Delay(from, to, payload)`); if it is random,
also implement `core.RandomDelay`, whose `RandomDelay` receives the
**sender's** delay stream — never keep your own generator. Delays below 1
are raised to 1 by the engine. A model is configuration: it must not keep
state that changes during the run, because a campaign may build one per run
but a user may also share one.

### A loss model

Implement `core.LossModel` (`Lost(rng, from, to, payload)`) in
`pkg/network`, drawing only from the `rng` it receives (the sender's loss
stream).

### A failure model

Implement `core.FailureModel`: `Outages(nodes, topo, rng)` is called once
before the run; return outages (node or link, from `At` to `Until`, 0 for
never), drawing only from `rng`. Overlapping outages are merged for you. A
helper that builds a common `Schedule` goes in `pkg/faults`.

### An adversary strategy

Implement `core.Adversary` in `pkg/adversary`, preferably by composing the
building blocks there. Rules:

- draw randomness from `ctl.Rand()` or `p.Rand()`;
- keep the strategy's memory in the adversary value, not in the puppets'
  state (`Puppet.State` is read-only);
- start from `p.Honest()` when the attack is a deviation from the correct
  behaviour, and `Perform` what you keep;
- write a test on a real algorithm showing the property it breaks, and the
  threshold at which it does (see `pkg/adversary/strategies_test.go`).

### A measure

An `experiment.Measure` is a name, a kind and an `Eval` on a finished run.
Write it on **outputs** (`pkg/outputs` vocabulary), not on an algorithm's
private variables, so it applies to every algorithm that emits them; put it
in `pkg/metrics` with a test. Mark runs where it does not apply as
`Missing`. A new kind of aggregate is a change to `pkg/experiment`,
`pkg/stats` and pydiasim together.

### A trace consumer

Implement `core.Sink` (`Emit(Record)`) and pass it in `SimConfig.Trace`. It
is called synchronously for every record: keep it cheap, and do not keep
the `Record`'s `Payload` if the algorithm may reuse it.

### An algorithm

See `CONTRIBUTING.md` and the existing examples: a package in `examples/`,
a README with the fixed sections (specification, assumptions, limits), and a
test of the specification on its outputs, inside and outside its
assumptions.

## Changes to the core

These need the chapters on the engine and the trace. For each, the places
that must change together:

| Change | Touch |
|---|---|
| a new kind of event | `eventType` and its name; where it falls in the canonical order (its `CreatedAt`, `Origin`, `SeqNum`); `compute` and `commitResult`; a record if it is a decision; replay if it must be replayed |
| a new action a handler can record | `ActionType` / `Action` fields; the method that records it on `Node` (and `Puppet`); its case in `applyActions`; its record |
| a new kind of record | the `Kind` constant (at the end), its name and level, a `Logger` method, `Record.Details`, the comment saying which fields it sets; `jsonRecord` and `appendJSON` if it uses a new field |
| a new random choice | a new stream (chapter 4); a record if it shapes the execution (chapter 6) |
| a new field of `SimConfig` | its zero value must keep the old behaviour; `Validate` if it can be wrong; the doc comment; the RUN header if it is needed to reproduce a run |
| a new power of the adversary | `ThreatModel` and its check, or a `Control` method; refusal recorded as `ADV_REFUSED`; budget if it is limited |

Keep the core readable: standard data structures, small functions, comments
that say why. An optimization must earn its place with a measurement
([chapter 8](08-performance.md)).

## The checklist

Before a pull request (see also `CONTRIBUTING.md`):

```bash
gofmt -l .        # prints nothing
go vet ./...
go test ./...
go test -race ./pkg/core ./pkg/experiment   # if you touched shared state or campaigns
cd pydiasim && pytest                        # if you touched campaigns or their files
```

What the tests guard:

| Invariant | Guarded by |
|---|---|
| determinism, canonical order, refactorings change nothing | golden traces, `pkg/core/golden_test.go` (every example, ring and mesh, five failure scenarios, complete trace and final state); reference scenarios, `internal/campaigns` (252 runs by trace fingerprint) |
| execution semantics (order, crashed nodes run nothing, clean restart, horizon, payload isolation) | `pkg/core_test/semantics_test.go` |
| the API for algorithms | `pkg/core_test/api_test.go` |
| replay and divergence | `pkg/core/replay_test.go` |
| adversary, threat model, budget | `pkg/core_test/adversary_test.go`, `pkg/adversary/strategies_test.go` |
| the JSON format | `pkg/trace` tests, including the byte-for-byte comparison of the encoder |
| campaigns reproducible across workers; statistics | `pkg/experiment`, `pkg/stats` tests |
| every exported identifier documented | `internal/doccheck` |
| the tutorial's quoted outputs | `examples/tutorial/lessonNN` |

A change meant to alter behaviour regenerates the golden traces
(`go test ./pkg/core -run TestGolden -update`) and the reference scenarios
(`go test ./internal/campaigns -update`), and explains the difference in the
pull request.
