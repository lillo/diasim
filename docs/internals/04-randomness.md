# 4. Randomness

Every random choice of a run — a delay, a loss, a failure, the choice of
Byzantine nodes, the adversary's moves, an algorithm's coin — comes from a
**stream**: a generator that belongs to one component and, where it makes
sense, to one node. The code is in `pkg/core/streams.go`.

## The streams

| Component | Granularity | Used by |
|---|---|---|
| `delays` | per sending node | `SeededDelay` and any `RandomDelay` |
| `delay.static` | one | the values `FixedDelay` and `PerLinkDelay` fix at the start |
| `failures` | one | random failure models (`FailureConfig`) |
| `byzantine` | one | `ByzantineNodeRate` |
| `adversary` | per Byzantine node | `Puppet.Rand` |
| `adversary.global` | one | the adversary's `View.Rand` |
| `algorithm` | per node | `Node.Rand` |
| `loss` | per sending node | `LossModel` |

## Derivation

`newStreams(Seed, Replication)` mixes the two numbers into a base with
SplitMix64. The stream of a component and a node is seeded from the base,
the FNV hash of the component's name and the FNV hash of the **node's name**
(`streams.key`), mixed again with SplitMix64. The generator is PCG from
`math/rand/v2`, wrapped as a `math/rand` source so that the draws of the
exported `core.Rand` keep the same sequences; a stream costs one allocation
and a few dozen bytes, so one per node is affordable at a million nodes.
Node streams are created on first use.

## Why it is done this way

- **Separate streams make runs comparable.** If all components shared one
  generator, an extra message would shift every later draw: the failures,
  the adversary, the other nodes' delays would all change, and comparing two
  variants of an algorithm on "the same" scenario would compare different
  scenarios. With separate streams, a change in one component leaves the
  others' choices unchanged.
- **Per-node streams make draws independent of scheduling.** A node draws
  from its own streams in its own order, whatever the order in which nodes
  are run.
- **Keying by name, not by ID**, keeps a node's streams the same however
  the nodes are listed: reordering `SimConfig.Nodes` changes the canonical
  order of simultaneous events, but not what each node draws.
- **Mixing, not adding.** `Seed + Replication` would make seed 1,
  replication 2 equal to seed 2, replication 1; SplitMix64 gives unrelated
  streams for nearby numbers. `Seed` is the scenario and `Replication`
  numbers independent repetitions (the ns-3 convention): campaigns vary the
  replication, so the same replica of two scenarios sees the same choices,
  which makes paired comparisons valid ([chapter 7](07-campaigns.md)).

## Rules for contributors

- Never use `math/rand`'s global functions, `time.Now`, or map iteration
  order to make a choice. Draw from a stream.
- A new random component gets a **new stream** with its own component
  name: never borrow another component's stream, or adding your draws
  changes its sequence. Add the name to the constants and to the table in
  `streams.go`.
- Changing how an existing stream is derived changes every run: the golden
  traces and the reference scenarios will tell you, and the change must be
  deliberate.
