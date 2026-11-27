# Contributing to DIASIM

Thanks for helping. This page says how a change gets into DIASIM.

## Workflow

1. **Work on your own branch**, named after you and the topic
   (`<name>/<topic>`, e.g. `galletta/gossip-push-pull`), from an up-to-date
   `master`.
2. **Commit under your own name and email.** Each commit does one thing;
   its message starts with the area it touches (`core:`, `examples:`,
   `experiment:`, `tutorial:`, `pydiasim:`, …) and says what changes and
   why.
3. **Open a pull request** against `master`. The maintainer reviews it and
   merges it. When several commits are squashed into one, each author is
   kept with a `Co-authored-by: Name <email>` line in the message.
4. **Add yourself to [CONTRIBUTORS.md](CONTRIBUTORS.md)** in the same pull
   request, saying what you contributed (the contribution, not your role).

Before changing the simulator itself, read
[the internals](docs/internals/README.md): the architecture, the invariants
a change must keep, and where each kind of extension belongs.

## Before opening a pull request

The continuous integration checks every pull request, and a pull request is
merged only when they pass and the maintainer has approved it. Run the same
checks locally before pushing:

```bash
gofmt -l .          # prints nothing
go vet ./...
go test -short ./...
cd pydiasim && pytest   # if you touched pydiasim or the campaigns
```

`-short` skips the reference campaigns of `internal/campaigns`, which take
about a minute; the continuous integration runs them after every merge into
`master`. If you change the simulator itself, run `go test ./...` without
`-short` before opening the pull request.

The Python tests need `pydiasim` installed with its development
dependencies: `uv sync` in `pydiasim/`, or
`pip install -e './pydiasim[plots]' pytest`.

- **Tests come with the code.** A new algorithm in `examples/` has a README
  with the fixed sections of the other examples and a test of its
  specification on its outputs, inside and outside its assumptions. A
  change to the core has a test that fails without it.
- **Golden traces and reference scenarios** (`pkg/core/testdata/golden`,
  `internal/campaigns`) must stay unchanged by a refactoring. If the change
  is meant to alter behaviour, regenerate them with `-update` and explain
  the diff in the pull request.
- **Documentation**: every exported identifier has a doc comment
  (`internal/doccheck` fails otherwise). If you change something the
  tutorial shows, update the lesson and its program in
  `examples/tutorial`: every output quoted in a lesson comes from its
  program.
- **Determinism**: a run depends only on its configuration and seed. Draw
  randomness only from the simulator's streams (`n.Rand()`), never from
  `math/rand`, the clock or the iteration order of a map.

## The tests

- `pkg/core/golden_test.go` — **golden regression tests**: every example, on
  ring and full mesh, in five failure scenarios; the complete trace and the
  final state of every node are compared with `pkg/core/testdata/golden`.
  Regenerate with `go test ./pkg/core -run TestGolden -update`.
- `internal/campaigns` — **regression on the reference scenarios**: 252 runs
  of the two reference campaigns, compared by trace fingerprint. Regenerate
  with `go test ./internal/campaigns -update`.
- `pkg/core_test/semantics_test.go` — execution semantics: event order,
  crashed nodes run no code, clean restart, horizon, payload isolation.
- `pkg/core_test/api_test.go` — the API for algorithm writers (state
  variables, Broadcast/Multicast, timers, outputs, notes, stop conditions,
  marks, the simulator's view).
- `pkg/core/replay_test.go` — replay reproduces a run, also from a JSON file,
  and detects divergences; `TestOutputsMatchState` checks the examples'
  outputs against their state.
- `pkg/core_test/adversary_test.go`, `pkg/adversary/strategies_test.go` — the
  adversary API, the threat model, the budget, and the strategies on real
  algorithms (e.g. `SplitBrain` breaks Bracha's agreement exactly when the
  coalition reaches a third of the nodes); `pkg/core_test/byzantine_test.go`
  — the examples under failures.
- `pkg/trace/trace_test.go` — JSON round trip, the grouped view, filters.
- `pkg/stats`, `pkg/experiment`, `pkg/metrics` — statistics against published
  reference values; the campaign runner (design, determinism across workers,
  sequential stopping, reopening a run); the measures.
- `examples/*/*/*_test.go` — each example's specification on its outputs,
  inside and outside its assumptions; `examples/tutorial/lessonNN` — the
  programs of the tutorial.
- `internal/doccheck` — every exported identifier is documented.
- `pydiasim/tests` (`pytest`) — loading the runs, the analyses, and the same
  intervals as the Go campaign on the runs of lesson 15.

## License

DIASIM is released under the [MIT License](LICENSE). By contributing, you
agree that your contribution is released under the same license.
