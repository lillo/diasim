# 2. Reading a trace

In the previous lesson you only looked at the value each node had received
at the end of the simulation. In this lesson we introduce the notion of
**trace**: a record of everything that occurred during a run of the
simulation, for example every node that started, every message delivered,
every output. It is the main debugging tool of DIASIM, because it describes
exactly what happened.

The code is in
[`examples/tutorial/lesson02/main.go`](../../examples/tutorial/lesson02/main.go):
it is the algorithm of lesson 1, with three changes: the trace is turned on,
messages print readably, and nodes write notes in the trace.

## Turning the trace on

The simulator always records the trace; three fields of `SimConfig` say
where it goes:

```go
sim := core.New(core.SimConfig{
	...
	LogOutput: os.Stdout,      // the trace as text, in the terminal
	LogLevel:  core.LevelInfo, // without the DEBUG records (sends, timers)
	Trace:     []core.Sink{jsonl},
})
```

- `LogOutput` is where the trace is printed as text, one line per record:
  here the terminal. Without it nothing is printed (lesson 1 also set it to
  `io.Discard`, which throws the text away).
- `LogLevel` specifies how much of it is printed. Every record has a level:
  `DEBUG` for the most detailed ones (every send, when each message is
  scheduled to arrive), `INFO` for deliveries, outputs and the start and end
  of the run, `WARN` for what goes wrong. `core.LevelInfo` prints `INFO` and
  `WARN`, and hides `DEBUG`.
- `Trace` lists further destinations of the trace, called *sinks*. Unlike
  `LogOutput`, a sink receives every record, whatever the level, as data
  rather than text. Here the only sink is a file in JSON Lines format —
  one record per line, readable by programs — so that the trace can be
  examined again after the run (see "The trace by step" below):

```go
f, err := os.Create("results/lesson02.jsonl")
if err != nil {
	panic(err)
}
jsonl := trace.NewJSONWriter(f) // a sink writing JSON Lines (package github.com/lillo/diasim/pkg/trace)
```

and, after the run, `jsonl.Close()` writes what is left in its buffer and
closes the file; like writing, closing can fail (a full disk), so its error
is checked too.

The simulator also keeps the trace in memory: after the run,
`sim.Logger().Records()` returns it. It can be used to check the whole
history of the run, for example to count how many messages the algorithm
exchanged (lesson 3).

## Messages that read well

The trace prints a message's payload with Go's `%v`, which for our `Msg`
gives `{hello}`. A `String` method — Go's standard way to say how a value
prints — makes it readable:

```go
func (m Msg) String() string { return fmt.Sprintf("FLOOD(%v)", m.Value) }
```

## Notes

A node can write its own lines in the trace with the method `n.Note`, which
takes a format and arguments like `fmt.Printf`. In the code below, a node
notes when it ignores a copy of the value it already has. The sender
`m.From` is an identifier; `n.NameOf` gives its name, which is what a person
reading the trace wants:

```go
if received.Get(n) {
	n.Note("already have it, ignoring the copy from %s", n.NameOf(m.From))
	return
}
```

## Run it

```bash
go run ./examples/tutorial/lesson02
```

```
t=0    INFO  RUN            SIMULATOR  seed=1 nodes=6 delay=SeededDelay{1,5}
t=0    INFO  SIM_START      SIMULATOR  nodes=6
t=0    INFO  NODE_START     N0         node initialised
t=0    INFO  OUTPUT         N0         deliver=hello
t=0    INFO  NODE_START     N1         node initialised
...
t=3    INFO  MSG_DELIVER    N1         from=N0 payload=FLOOD(hello)
t=3    INFO  OUTPUT         N1         deliver=hello
t=5    INFO  MSG_DELIVER    N5         from=N0 payload=FLOOD(hello)
t=5    INFO  OUTPUT         N5         deliver=hello
t=6    INFO  MSG_DELIVER    N2         from=N1 payload=FLOOD(hello)
t=6    INFO  OUTPUT         N2         deliver=hello
t=8    INFO  MSG_DELIVER    N3         from=N2 payload=FLOOD(hello)
t=8    INFO  OUTPUT         N3         deliver=hello
t=9    INFO  MSG_DELIVER    N4         from=N5 payload=FLOOD(hello)
t=9    INFO  OUTPUT         N4         deliver=hello
t=12   INFO  MSG_DELIVER    N3         from=N4 payload=FLOOD(hello)
t=12   INFO  NOTE           N3         already have it, ignoring the copy from N4
t=13   INFO  MSG_DELIVER    N4         from=N3 payload=FLOOD(hello)
t=13   INFO  NOTE           N4         already have it, ignoring the copy from N3
t=13   INFO  SIM_END        SIMULATOR  steps=13
```

### How to read a line

Each line is a **record**, made of five columns:

```
t=3    INFO  MSG_DELIVER    N1         from=N0 payload=FLOOD(hello)
│      │     │              │          └ the details, which depend on the kind
│      │     │              └ the node the record is about (SIMULATOR: the simulator itself)
│      │     └ the kind of record
│      └ the level
└ the logical time
```

This line reads: at time 3, a message from N0 carrying `FLOOD(hello)` was
delivered to N1.

The kinds of record in this trace are:

| Kind | Meaning |
|---|---|
| `RUN` | the configuration of the run: seed, engine, number of nodes, delay model. With it the run can be repeated exactly |
| `SIM_START`, `SIM_END` | the run starts, and ends (`steps` is the number of events processed) |
| `NODE_START` | a node starts: the simulator calls its `OnStart` |
| `MSG_DELIVER` | a message is delivered to the node: the simulator calls its `OnMessage` |
| `OUTPUT` | the node emits an output: here, it delivers the value |
| `NOTE` | a line the node wrote with `n.Note` |

The sends are not shown: they are `DEBUG` records (`MSG_SEND`, and
`MSG_SCHED` for when the message will arrive), hidden by `LevelInfo`.

### What happened

Now we read the trace in order, with the ring topology of the network in
mind (N0–N1–N2–N3–N4–N5–N0):

1. At t=0 every node starts. Only N0 is the initiator: it delivers the value
   (`OUTPUT N0 deliver=hello`) and sends it to its two neighbours, N1 and N5.
2. The message to N1 takes 3 time units: at t=3 N1 delivers the value and
   forwards it to N2. The message to N5 takes 5: at t=5 N5 delivers it and
   forwards it to N4. The value now travels around the ring in both
   directions.
3. Clockwise it reaches N2 at t=6 and N3 at t=8; counter-clockwise, N4 at
   t=9.
4. N3 and N4 each forward the value to the other. At t=12 N3 receives the
   copy from N4, and at t=13 N4 the copy from N3: both already have the
   value, so they ignore the copy, and write a note saying so.
5. Nothing is left to happen — no message in flight, no timer — so the run
   ends at t=13 (`SIM_END`), after 13 events: 6 starts and 7 deliveries.

## The trace by step

The text trace is in time order, and with many nodes the lines of different
nodes interleave. The run also saved the trace in `results/lesson02.jsonl`
(JSON Lines, one record per line), and the command `cmd/trace` shows it
grouped by **step**: one event of a node, with everything it caused.

```bash
go run ./cmd/trace -node N3 results/lesson02.jsonl
```

```
t=0     N3    start
t=6     N2    ← N1#1 from N1  FLOOD(hello)
              output deliver = hello
              send N2#1 → N3  FLOOD(hello)  arrives t=8
t=8     N3    ← N2#1 from N2  FLOOD(hello)
              output deliver = hello
              send N3#1 → N4  FLOOD(hello)  arrives t=13
t=9     N4    ← N5#1 from N5  FLOOD(hello)
              output deliver = hello
              send N4#1 → N3  FLOOD(hello)  arrives t=12
t=12    N3    ← N4#1 from N4  FLOOD(hello)
              note: already have it, ignoring the copy from N4
...
```

`-node N3` shows the steps of N3 and those that sent something to N3. Every
message has an identity, *sender#n*: `N2#1` is the first message N2 sent.
Follow one message from its send to its delivery with `-msg`:

```bash
go run ./cmd/trace -msg N0#1 results/lesson02.jsonl
```

```
t=0     N0    start
              send N0#1 → N1  FLOOD(hello)  arrives t=3
t=3     N1    ← N0#1 from N0  FLOOD(hello)
```

Other filters: `-from 5 -to 10` (a time window), `-level info`, and `-counts`
(how many records of each kind: here 7 messages sent and delivered, 6
deliveries, 2 notes). `go run ./cmd/trace -h` lists them.

## Same seed, same run

Run lesson 2 twice: the trace is identical, line by line. DIASIM is
deterministic: every random choice — every delay — comes from the seed.
Change `Seed` and the delays change, and with them the trace; but each seed
always gives its own run. This is what makes a bug reproducible: a failing
run is a seed you can run again, and look at, as many times as you need.

## Exercises

1. Set `LogLevel: core.LevelDebug`. What do the `MSG_SEND` and `MSG_SCHED`
   records add?
2. Find a seed where N3 receives its two copies in the opposite order (first
   from N4). How did the trace change?
3. On a full mesh of six nodes, how many copies does each node ignore? Check
   with `-counts`.

Next: [3. Testing an algorithm](03-testing-an-algorithm.md) — from
looking at one run to checking many.
