# 6. Trace and replay

The trace is the complete account of a run: every start, send, delivery,
drop, timer, output, failure and adversary action, as a sequence of typed
records. It is how people read a run, how replay reproduces one, and how
regression tests detect that a change altered behaviour.

## Records

A `Record` (`pkg/core/trace.go`) is a flat struct: time, `Kind`, `Level`, and
a fixed set of fields whose meaning depends on the kind — `Node`, `Event`,
`From`, `To`, `Seq`, `Link`, `At`, `Count`, `Payload`, `Name`, `Text`. The
comment of each `Kind` constant says which fields it sets; keep it exact,
because the text view, the JSON format and `DecisionsFrom` all rely on it.

Two fields deserve attention:

- **`Node` and `Event`** say which node event caused the record: the node
  that handled it, and the position of that event among the node's events
  (from 1; 0 for the simulator's own records). They group a delivery with
  everything it caused, which is how `pkg/trace` shows a run step by step.
- **`Link`** on `MSG_SCHED` is the message's position on its link
  (the K-th message on `From→To`): it is the key of the message's delay in
  the decision record.

Records are formatted as text only when printed (`Record.Details`,
`Record.Entry`), with node IDs printed by name through the run's `Nodes`.

## The logger

`Logger` (`trace.go`) receives every record (`emit`) and

1. counts it by kind — always, so `Simulator.Count` works even when the
   trace is discarded;
2. keeps it in memory unless `SimConfig.DiscardTrace` (in fixed-size chunks,
   `recordStore`, so the store never copies records as it grows);
3. prints it as text if `LogOutput` is set and the level is high enough;
4. passes it to every `Sink` of `SimConfig.Trace`.

Each kind of record has its own small method (`msgSend`, `timerFire`, …)
that fills the fields; the engine calls those, never `emit` directly. A
record costs no allocation to emit.

A `Sink` is the extension point for anything that consumes the trace while
the run goes: a file, a counter, an online measure. Sinks are called
synchronously, in order, from the engine.

## JSON Lines

`pkg/trace` writes and reads traces as JSON Lines (`JSONWriter`, `ReadJSON`,
`ReadJSONFile`; `CreateJSONFile` compresses with gzip when the name ends in
`.gz`). Each line is one record; node IDs are written as **names**, and the
first record (`RUN`) lists the names of the nodes in ID order, from which
the reader rebuilds the table. Payloads are written as text with their Go
type: arbitrary Go values cannot be read back, and the text is what replay
compares.

The writer uses a hand-written encoder (`encode.go`) that produces exactly
the bytes `encoding/json` would, for speed (writing a trace was most of the
cost of a large run that saved it). A test compares the two on difficult
inputs. **If you add a field to `jsonRecord`**, add it to `appendJSON` in the
same position, and the test will tell you if the bytes differ.

## The decision record and replay

Everything the simulator decides, and the algorithm does not, is in the
trace (`replay.go`):

| Decision | Record |
|---|---|
| the delay of each message | `MSG_SCHED`: `At - Time`, keyed by `(From, To, Link)` |
| the failure schedule | `SCHEDULE` |
| the Byzantine nodes | `NODE_BYZANTINE` |
| seed, replication, nodes | `RUN` |

`DecisionsFrom` extracts them from records (in memory, or read back from
JSON) into a `Decisions`. With `SimConfig.Replay`, the simulator takes its
seed, replication, failures and Byzantine nodes from there, and the
`replayer` serves the recorded delay of each message at commit, keyed by its
link position. A replay is therefore the recorded run even with another delay
model or a version of the code that draws random numbers differently — as
long as the algorithm sends the same messages.

When it does not, the run **diverges**: a message that was not sent in the
recorded run, a payload that differs (compared as text with
`Nodes.Sprint`), or recorded messages never sent. The first divergence is
recorded (`DIVERGENCE`), the run stops, and `Simulator.Divergence` says how.
This is what makes replay a debugging tool: change the algorithm, replay,
and see the first point where the execution differs.

**Not yet recorded:** losses decided by `SimConfig.Loss` and the adversary's
choices. A replay of a run with losses needs the same seed; recording them
is roadmap item REP1.

## Rules for contributors

- A new decision of the simulator (anything random or configured that
  shapes the execution) must be recorded, or replay silently becomes
  another execution.
- A new kind of record: add the `Kind` constant at the end of the list
  (kinds are numbered by position, and the counters are indexed by kind),
  its name, its level, a logger method, its `Details` text, and say in its
  comment which fields it sets.
- Golden traces (`pkg/core/testdata/golden`) compare complete traces: a new
  record kind emitted in existing scenarios changes them, deliberately.
