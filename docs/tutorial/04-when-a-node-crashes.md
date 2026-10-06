# 4. When a node crashes

So far flooding has run under strong assumptions: no node crashes, no
message is lost. Real networks break both. In this lesson you learn how
DIASIM simulates crashes and message losses, and you use them to find where
flooding fails. The problem is not to fix the algorithm yet (that is
lesson 5), but to understand *which* failures break it, and why.

The code is in [`tutorial/lesson04/`](../../tutorial/lesson04): `main.go`
is the flooding of lesson 3, run on a line with one crash and then on
networks that lose messages; `main_test.go` turns what we find into tests.

## How a node fails

DIASIM uses the **crash-recovery** model: a node can stop at any moment,
and later start again.

- While a node is **crashed**, it handles no event: the simulator calls none
  of its handlers, and every message that arrives at it is dropped.
  Messages it sent before the crash are already on their way, and they
  arrive.
- When it **recovers**, the node restarts cleanly, as a computer that
  reboots: its variables are back to their initial value, its timers are
  gone, and the simulator calls `OnStart` again. Whatever the node knew
  before the crash is lost. (Lesson 6 shows how to keep some of it.)

A crash never interrupts a handler: a handler runs entirely, or not at all.
A node therefore cannot crash "half way" through a broadcast, after sending
to some neighbours and not to the others.

## Crashing a node

Two fields of `SimConfig` schedule crashes and recoveries at given times:

```go
cfg := config(ids, topology.Line(ids), 1)
cfg.Delay = &core.FixedDelay{Min: 1, Max: 1} // every message takes 1
cfg.ScheduledCrashes = map[core.NodeID]int64{"N2": 1}
cfg.ScheduledRecoveries = map[core.NodeID]int64{"N2": 10}
```

- `ScheduledCrashes` maps a node to the time it crashes: here N2 at t=1.
- `ScheduledRecoveries` maps a node to the time it recovers: here N2 at
  t=10. A node with a crash and no recovery stays down for good.
- `FixedDelay{Min: 1, Max: 1}` replaces the random delays: every message
  takes exactly 1 time unit. With fixed delays the run is easy to follow,
  and the time at which the value reaches each node is known in advance:
  on the line N0–N1–N2–N3–N4–N5, node Ni gets it at t=i.

`config` is the helper of lesson 3, and here it prints the trace at level
`INFO`, as in lesson 2.

## Run it

```bash
go run ./tutorial/lesson04
```

```
t=0    INFO  RUN            SIMULATOR  seed=1 mode=sequential nodes=6 delay=FixedDelay{1,1}=1
t=0    INFO  SIM_START      SIMULATOR  nodes=6
t=0    INFO  NODE_START     N0         node initialised
t=0    INFO  OUTPUT         N0         deliver=hello
...
t=1    WARN  NODE_CRASH     N2         node crashed
t=1    INFO  MSG_DELIVER    N1         from=N0 payload=FLOOD(hello)
t=1    INFO  OUTPUT         N1         deliver=hello
t=2    WARN  MSG_DROP       N2         from=N1 reason=node crashed
t=10   INFO  NODE_RECOVER   N2         node recovered
t=10   INFO  NODE_START     N2         node initialised
t=10   INFO  SIM_END        SIMULATOR  steps=10
missing: [N2 N3 N4 N5]
```

Three new kinds of record appear, two of them at level `WARN`, the level of
what goes wrong:

| Kind | Meaning |
|---|---|
| `NODE_CRASH` | the node crashes |
| `MSG_DROP` | a message is not delivered; `reason` says why: here the receiver is crashed |
| `NODE_RECOVER` | the node recovers; the `NODE_START` that follows is the clean restart, which calls `OnStart` |

Read the trace in order: N2 crashes at t=1; N1 gets the value at t=1 and
forwards it to N2; the message arrives at t=2, while N2 is down, and is
dropped. At t=10 N2 restarts, with `received` false, and waits for a value
that nobody will send again: N1 forwarded it once, and naive flooding never
sends twice on the same link. N3, N4 and N5 depend on N2, and they never
get it either. The run ends at t=10, when no event is left.

The last line comes from a small helper in `main.go`, which lists the nodes
that delivered nothing:

```go
func missing(sim *core.Simulator, ids []core.NodeID) []core.NodeID {
	var out []core.NodeID
	for _, id := range ids {
		if len(outputs.Deliver.Values(sim, id)) == 0 {
			out = append(out, id)
		}
	}
	return out
}
```

## What should the algorithm guarantee?

With crashes, the specification of lesson 3 has to be restated: a node that
crashes for good cannot deliver anything, and no algorithm can be blamed for
it. The usual statement asks the guarantee of the nodes that are up at the
end:

- **validity**: if the nodes that are up at the end form a connected
  network, each of them delivers the initiator's value.

In our run every node is up at the end, the line is connected, and four
nodes out of six have no value: naive flooding does not satisfy this
property. The simulator says which nodes are up: `sim.IsCrashed(id)`
reports whether a node is crashed now, and `sim.IsCorrect(id)` whether it
is up and not Byzantine (lesson 8) — the nodes the specification speaks
of.

Note *when* N2 crashed. The same crash at t=3, after N2 has received and
forwarded the value, harms nobody: N2 restarts without the value in
`received`, but every node already has it, and nothing is lost. A failure
breaks flooding only if it happens at the wrong time, while the value goes
by. This is why random tests can miss such bugs, and why targeted runs
(lesson 3) are worth writing.

## Losing messages

The second way a network fails is by losing messages. A **loss model**
decides, for each message, whether it is lost; it is set in `SimConfig.Loss`:

```go
cfg.Loss = network.Bernoulli{P: 0.1} // lose 10% of the messages
```

`network.Bernoulli{P: 0.1}` (package `diasim/pkg/network`) loses each
message independently with probability 0.1. The draws come from the seed,
like the delays, so a run with losses is reproducible too. A lost message
appears in the trace as a `MSG_DROP` with `reason=lost`.

The second part of `main` runs flooding with this loss model on 12 nodes,
on three topologies, with 100 seeds each, and counts the runs in which
some node delivered nothing:

```
line:  72 runs out of 100 leave some node without the value
ring:  40 runs out of 100 leave some node without the value
mesh:   0 runs out of 100 leave some node without the value
```

On a line, the value must cross all 11 links, and each crossing succeeds
with probability 0.9: all of them succeed with probability 0.9¹¹ ≈ 0.31,
so about 69% of the runs should fail — 72 out of 100 is close. A ring
offers two paths to each node, and a full mesh many, so a single lost
message rarely matters: redundancy hides losses. It does not remove them,
and it is paid for in messages: on the mesh every node sends to all the
others.

These 100 runs illustrate the effect; they do not measure it. Lesson 3
explained why: to state how often flooding fails, under which model of
losses, with which confidence, you need an experiment campaign (lesson 11).

## Failures at random

Scheduled crashes are for targeted runs. To draw crashes at random — in
tests over many seeds, and in campaigns — `SimConfig.Failures` takes a
`core.FailureConfig`:

```go
cfg.Failures = &core.FailureConfig{
	NodeFailureRate:    0.2, // 20% of the nodes crash, once
	FailureDurationMin: 5,   // and stay down between 5
	FailureDurationMax: 20,  // and 20 time units
	FirstFailureAfter:  1,
}
```

The crashed nodes, the times and the durations are drawn from the seed.
`LinkFailureRate` does the same for links: a failed link loses every message
until it recovers.

## Tests of a limit

The tests in `main_test.go` do not check the specification: flooding does
not satisfy it under failures. They check what we found, so that it is
written down and stays true:

```go
func TestCrashAtTheWrongTime(t *testing.T) {
	sim, ids := crashRun(1, 10)
	want := []core.NodeID{"N2", "N3", "N4", "N5"}
	if got := missing(sim, ids); !slices.Equal(got, want) {
		t.Errorf("missing %v, want %v", got, want)
	}
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			t.Errorf("%s is not up at the end", id)
		}
	}
}
```

`crashRun(crash, recover)` builds and runs the simulation above, with N2
down between the two times. The test checks that the four nodes miss the
value, although every node is up at the end: the run is a counterexample to
validity. `slices.Equal`, from Go's standard library, compares two lists.
`TestCrashAtAnotherTime` checks that the crash at t=3 is harmless, and
`TestLosses` that the line loses the value in some of the 100 runs and the
mesh in none.

Such tests document a limit of the algorithm. When the next lesson makes
flooding reliable, the counterexample must stop being one: the test that
expects four missing nodes becomes a test that expects none.

## Exercises

1. Run the crash of N2 on a ring (`topology.Ring(ids)`). Which nodes miss
   the value now, and why?
2. Crash the initiator: N0 down from t=1 to t=3. Look at `sim.Violations()`
   and at the outputs of N0. What happened at the restart? (Lesson 6 is
   about this.)
3. Run the loss experiment with `P: 0.01` and `P: 0.3`. Compute the
   expected failure rate on the line, and compare.
4. Use `Failures` instead of the scheduled crash, with 100 seeds on a ring
   of 12 nodes. In how many runs does some node that is up at the end miss
   the value? Use `sim.IsCorrect` to skip the nodes that are down.

Next: [5. Acknowledgements and timers](05-acknowledgements-and-timers.md) — making flooding survive crashes and
losses.
