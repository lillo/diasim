# 2. Reading a trace

Lesson 1 printed only the result. In this lesson you look at **how** the run got
there: the trace, the record of everything the simulator did. It is the main
debugging tool of DIASIM, and it is exact: it is not a log the algorithm
writes, it is what happened.

The code is in [`tutorial/lesson02/main.go`](../../tutorial/lesson02/main.go): the
same flooding, with three changes.

## Turning the trace on

```go
sim := core.New(core.SimConfig{
	...
	LogOutput: os.Stdout,      // the trace as text (the default)
	LogLevel:  core.LevelInfo, // without the DEBUG records (sends, timers)
	Trace:     []core.Sink{jsonl},
})
```

`LogOutput` is where the text trace goes; lesson 1 sent it to `io.Discard`.
`LogLevel` hides the most detailed records: at `LevelDebug` you would also see
every send and when each message is scheduled to arrive.

## Messages that read well

The trace prints payloads with `%v`. A `String` method makes them readable:

```go
func (m Msg) String() string { return fmt.Sprintf("FLOOD(%v)", m.Value) }
```

## Notes

A node can write its own lines in the trace with `n.Note`. Here, when it
ignores a copy it already has:

```go
if received.Get(n) {
	n.Note("already have it, ignoring the copy from %s", m.From)
	return
}
```

## Run it

```bash
go run ./tutorial/lesson02
```

```
t=0    INFO  RUN            SIMULATOR  seed=1 mode=sequential nodes=6 delay=SeededDelay{1,5}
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

Each line is a record: the time, the level, the kind of record, the node it
is about (`SIMULATOR` for the simulator's own records), and the details. The
first line, `RUN`, is the configuration: with it, the run can be repeated.

Read the end of the run: the two waves of the value met between N3 and N4,
and each of them received a second copy from the other and ignored it. These
are the last two events: after them nothing is left to happen, and the run
ends.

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

Next: [3. Testing the specification](03-testing-the-specification.md) — from
looking at one run to checking many.
