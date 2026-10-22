# 3. Nodes, state and outputs

A `Node` (`pkg/core/node.go`) is two things at once: the view an algorithm
has of the node it runs on (its exported methods), and the simulator's
record of that node (its unexported fields). An algorithm can only reach
what a real node would know — its identity, its neighbours, its own state,
the time, its random stream — and never whether it is crashed or Byzantine.

## What a node holds

| Field(s) | Survives a crash? | Purpose |
|---|---|---|
| `id`, `nodes` | — | identity; the run's name table, shared, for `Name` |
| `crashed`, `byzantine` | `byzantine` does | status, read by the simulator |
| `state` | **no** (cleared by `restart`) | volatile variables (`NewVar`) |
| `stable` | yes | stable storage (`NewStableVar`) |
| `timers` | **no** | the declared timers' state |
| `restartCount` | yes | incremented by each recovery; stales the timers set before |
| `events`, `eventSeq`, `sent`, `linkSent` | yes, never reset | numbering: the node's events, the events it created, its messages, its messages per link |
| `emissions`, `violations`, `emitted` | yes, never reset | outputs and violations, as the simulator recorded them |
| `runtime`, `now`, `fired` | — | set by the engine for the handler being run |
| `rnd` | yes | the node's random streams, created on first use |

The counters that are never reset are what make message IDs, link
positions and trace attributions unique across restarts.

Most fields start empty and are filled on first use: a node that never sets
a timer has no timer map, a node that never draws a random number has no
stream. With a million nodes, what a node costs when idle matters
([chapter 8](08-performance.md)).

## Variables

A `Var[T]` (`state.go`) is a column of a table with a row per node: the
declaration is shared, the value is per node. `Get` and `Set` take the node.

Each declaration of a variable gets a **slot**, a small integer assigned
by a process-wide registry (`slots`, guarded by a mutex), which also keeps
the variable's name qualified by the declaring package (`ackflood.pending`)
for the dumps of the golden tests. A node keeps its values as a short list of
`(slot, value)` pairs (`state`), searched linearly: algorithms have a
handful of variables, and a short list is smaller and faster than a map.

Consequences worth knowing:

- Each declaration is a variable of its own, whatever its name: two
  packages can both have a `received`, and an oracle reads a variable by
  using the declared value (the package exports it, or exports the
  oracle). Variables are declared once, at package level: one declared in
  a handler would be a new variable at every call. Timers likewise, by
  declaration; outputs instead are identified by name, since the name is
  what specifications and metrics read, and a second declaration with
  another type or semantics panics.
- The registry is the only state shared between simulators. Slots only key
  the storage: they do not affect what a run does, so runs in parallel
  goroutines stay independent and deterministic.
- `Get` on a variable never set returns the zero value, or the initial
  value of `NewVarWith`; on a node, the initial value is stored, so that
  in-place updates of a slice or map obtained from `Get` are kept.

`StateReader` is what `Get` reads from: a `*Node` in a handler, a
`NodeView` (`Simulator.Inspect`) in an oracle, and `Puppet.State()` for the
adversary. `NodeView` is read-only: oracles cannot change a node.

## Timers

A declared `Timer` (`timer.go`) has, on each node that uses it, a
`timerState` with a **generation** counter. Every `Start`, `Every` and
`Stop` increments it; the tick event carries the generation it was armed
with. When the event comes due, `timerDue` fires it only if the generation
still matches. So resetting or stopping a timer never has to find and remove
an event from the queue: the stale event is discarded when it surfaces,
with a `TIMER_DISCARD` record saying why ("stopped", "restarted").

Two more checks, made in `handlers.run`:

- the tick event also carries the node's `restartCount` at the time it was
  set; after a crash and recovery the count differs and the timer is
  discarded ("set before restart"), even though the node's timer map was
  cleared;
- a periodic timer (`Every`) is armed again after it fires, unless the
  handler stopped or restarted it (`rearm`).

`Node.SetTimer` is an anonymous one-shot timer, for algorithms with a
single timer: it carries no name and no generation.

## Crash and restart

A crash (`evCrash`) sets `crashed`; from then on every event of the node is
discarded at compute time, and messages addressed to it are dropped when
they would be delivered. A recovery (`evNodeRecover`) calls `restart` —
volatile state and timers cleared, `restartCount` incremented, stop request
cleared — then runs `OnStart` as a fresh start. Stable variables, outputs
and all the numbering counters are kept.

## Outputs and violations

An `Output[T]` (`output.go`) is a declared observable fact with a
`Semantics`: `Once` (at most one value per instance), `Sequence` (the i-th
value is position i), `Current` (the value now). `Emit` records an action;
at commit the value becomes an `Emission` on the node and an `OUTPUT`
record, and for a `Once` output a second value for the same instance becomes
a `Violation` (`VIOLATION` record) instead of being silently accepted.

Outputs are the interface between algorithms and everything that judges
them: tests, oracles, `pkg/metrics`. They are kept even when the trace is
discarded, so a campaign can measure runs without storing their traces.
Package `pkg/outputs` holds the shared vocabulary (`Deliver`, `Decide`,
`Commit`, `Leader`, …) so that a measure written once applies to every
algorithm that emits it.
