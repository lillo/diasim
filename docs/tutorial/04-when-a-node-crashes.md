# 4. When a node crashes

So far flooding has run under strong assumptions: no node crashes, no
message is lost. Neither holds in a real network. In this lesson you learn
how DIASIM simulates crashes and message losses, and you use them to find
where flooding fails: here you understand *how* each failure breaks the
algorithm, and in the next lesson you fix it.

The code is in
[`examples/tutorial/lesson04/`](../../examples/tutorial/lesson04): `main.go`
is the flooding of lesson 3, run on a line with one crash, then on networks
that lose messages, and finally on a ring with crashes drawn at random;
`main_test.go` includes the tests.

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

The failures of a run are set in the field `Failures` of `SimConfig`. To
crash a specific node at a specific time, you specify a **schedule**: the
list of the periods in which nodes are down.

```go
cfg := config(nodes, topology.Line(nodes), 1)
cfg.Delay = &core.FixedDelay{Min: 1, Max: 1} // every message takes 1
cfg.Failures = core.Schedule{
	{Node: nodes.ID("N2"), At: 1, Until: 10},
}
```

`core.Schedule` is a list of `core.Outage`s, and each outage says that a
node is down for a while:

- `Node` is the node that crashes: here N2;
- `At` is when it crashes: here t=1;
- `Until` is when it recovers: here t=10. Without `Until` the node stays
  down permanently (the *crash-stop* model).

A node can appear in several outages, to crash and recover several times:

```go
cfg.Failures = core.Schedule{
	{Node: nodes.ID("N2"), At: 1, Until: 10},  // N2 crashes at 1 and recovers at 10,
	{Node: nodes.ID("N2"), At: 30, Until: 40}, // and again from 30 to 40
	{Node: nodes.ID("N5"), At: 5},             // N5 crashes at 5, permanently
}
```

If two outages of the same node overlap, the node is down for both: from
the start of the first to the end of the last.

In the code above we also changed the delay model, for convenience:
`FixedDelay{Min: 1, Max: 1}` replaces the random delays, so that every
message takes exactly 1 time unit. With fixed delays the run is easy
to follow, and the time at which the value reaches each node is known in
advance: on the line N0–N1–N2–N3–N4–N5, node Ni gets it at t=i. Crashes
work in the same way with random delays.

`config` is the helper of lesson 3, and here it prints the trace at level
`INFO`, as in lesson 2.

## Run it

```bash
go run ./examples/tutorial/lesson04
```

```
t=0    INFO  RUN            SIMULATOR  seed=1 nodes=6 delay=FixedDelay{1,1}=1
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
down at the end: []
```

Three new kinds of record appear in the trace, two of them at level `WARN`,
the level of what goes wrong:

| Kind | Meaning |
|---|---|
| `NODE_CRASH` | the node crashes |
| `MSG_DROP` | a message is not delivered; `reason` says why: here the receiver is crashed |
| `NODE_RECOVER` | the node recovers; the `NODE_START` that follows is the clean restart, which calls `OnStart` |

From the trace we have that: N2 crashes at t=1; N1 gets the value at t=1 and
forwards it to N2; the message arrives at t=2, while N2 is down, and is
dropped. At t=10 N2 restarts, with `received` false, and waits for a value
that nobody will send again: N1 forwarded it once, and naive flooding never
sends twice on the same link. N3, N4 and N5 depend on N2, and they never
get it either. The run ends at t=10, when no event is left.

The last two lines printed above come from two small helpers defined in
`main.go`. The first, `missing`, lists the nodes that delivered nothing, by
name (`sim.Nodes()` are the nodes of the run):

```go
func missing(sim *core.Simulator) []string {
	var out []string
	for _, id := range sim.Nodes().All() {
		if len(outputs.Deliver.Values(sim, id)) == 0 {
			out = append(out, sim.Name(id))
		}
	}
	return out
}
```

The second, `down`, lists the nodes that are crashed at the end of the run.
It is the same loop, with `sim.IsCrashed(id)`, which reports whether node
`id` is crashed now, in place of the outputs. Here it prints an empty list:
N2 recovered at t=10, and no node is down at the end.

## What should the algorithm guarantee?

The validity of lesson 3 asks *every* node to deliver the value. With
crashes, the algorithm cannot guarantee that: a node that crashes before the
value reaches it, and never recovers, cannot deliver anything, whatever the
other nodes do. Likewise, if the crashed nodes cut the network in two, the
value cannot reach the other side. The property must therefore be weakened,
to ask only for what an algorithm can achieve: the guarantee is given only
to the nodes that are up at the end of the run:

- **validity under crashes**: if the nodes that are up at the end form a
  connected network, each of them delivers the initiator's value.

Our run satisfies the hypothesis: `down at the end: []` says that every node
is up at the end, and a line of six nodes all up is connected. Yet
`missing: [N2 N3 N4 N5]` says that four of them have no value. The run is a
counterexample: naive flooding does not satisfy validity under crashes.

In tests, `sim.IsUp(id)` selects the nodes that are up (and not Byzantine,
lesson 8). It is not the same as `sim.IsCorrect(id)`: a *correct* node, in
the literature, is one that never fails during the run. Which of the two a
specification talks about depends on its failure model: when nodes crash
for good (crash-stop), the guarantees are for the correct nodes; when they
crash and recover (crash-recovery, as here), for the nodes that are up in
the end.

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

`network.Bernoulli{P: 0.1}` (package `github.com/lillo/diasim/pkg/network`) loses each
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

These 100 runs illustrate the effect, but they do not measure it. Measuring
how often flooding fails, under which model of losses and with which
confidence, is the job of experiment campaigns, at the end of the
tutorial.

## Failures at random

With a `Schedule` you choose which node crashes and when: it is the tool for
targeted runs, where you build on purpose the case you want to see. But you
do not always know in advance which crash is the dangerous one. To explore
many cases, DIASIM can also *draw* the crashes at random. This is done by
giving `SimConfig.Failures` a random **failure model** instead of a
schedule: `core.FailureConfig`. The third part of `main` uses it on a ring
of 12 nodes:

```go
cfg.Failures = &core.FailureConfig{
	NodeFailureRate:    0.25, // a quarter of the nodes crash, once
	FirstFailureAfter:  1,    // at a time between 1+1 and 1+10
	FailureDurationMin: 5,    // and stay down between 5
	FailureDurationMax: 20,   // and 20 time units
}
```

At the start of the run, the simulator draws:

- **which nodes crash**: a fraction `NodeFailureRate` of the nodes, rounded
  down, here 3 nodes out of 12, chosen at random;
- **when each crashes**: at `FirstFailureAfter` plus a random number
  between 1 and 10, here between t=2 and t=11;
- **for how long**: a random duration between `FailureDurationMin` and
  `FailureDurationMax`, here between 5 and 20 time units, after which the
  node recovers with a clean restart.

Each of these nodes crashes once, and always recovers. Every draw comes from
the seed: the same seed gives the same crashes, and another seed other
crashes. With seed 10 the run prints the crashes and the recoveries (the
`NODE_CRASH` and `NODE_RECOVER` records of the trace) and the two helpers:

```
t=8   NODE_CRASH   N6
t=8   NODE_CRASH   N5
t=10  NODE_CRASH   N8
t=17  NODE_RECOVER N6
t=21  NODE_RECOVER N8
t=25  NODE_RECOVER N5
missing: [N5 N6 N7 N8]
down at the end: []
```

On the ring, the value leaves N0 in both directions. Going down, N11, N10
and N9 get it, and N9's message reaches N8 at t=10, the very instant N8
crashes: the crash comes first, and the message is dropped. Going up, N1 to
N4 get it, but N4's message reaches N5 at t=13, while N5 is down (from t=8
to t=25). The two crashes stop the value in both directions, and the four
nodes between them never get it, although every node is up at the end. One
crash would not have been enough on a ring: the value would have gone round
the other way.

A schedule can name links too: `core.Outage{Link: &core.Link{From:
nodes.ID("N0"), To: nodes.ID("N1")}, At: 3, Until: 8}` makes the link from
N0 to N1 fail between t=3 and t=8. And
`LinkFailureRate` draws link failures at random, as `NodeFailureRate` does
for nodes: a fraction of the links fail, each once, at a random time and for
a random duration. A message sent on a failed link is lost (`MSG_DROP` with
`reason=link failed`).

## Tests of a limit

The tests in `main_test.go` do not check the specification: flooding does
not satisfy it under failures. They check what we found:

```go
func TestCrashAtTheWrongTime(t *testing.T) {
	sim := crashRun(1, 10)
	want := []string{"N2", "N3", "N4", "N5"}
	if got := missing(sim); !slices.Equal(got, want) {
		t.Errorf("missing %v, want %v", got, want)
	}
	for _, id := range sim.Nodes().All() {
		if !sim.IsUp(id) {
			t.Errorf("%s is not up at the end", sim.Name(id))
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

Such tests document a limit of the algorithm. In the next lesson we make
flooding reliable, and fix this counterexample.

## Exercises

1. Run the crash of N2 on a ring (`topology.Ring(nodes)`). Which nodes miss
   the value now, and why?
2. Crash the initiator: N0 down from t=1 to t=3. Look at `sim.Violations()`
   and at the outputs of N0. What happened at the restart? (Lesson 6 is
   about this.)
3. Run the loss experiment with `P: 0.01` and `P: 0.3`. Compute the
   expected failure rate on the line, and compare.
4. Make N2 crash twice on the line: from t=1 to t=10, and from t=20 to
   t=30. Does the second crash change anything? Why?
5. Replace the schedule with a `core.FailureConfig`, and run 100 seeds on a
   ring of 12 nodes. In how many runs does some node that is up at the end
   miss the value? Use `sim.IsUp` to skip the nodes that are down.

Next: [5. Acknowledgements and timers](05-acknowledgements-and-timers.md) —
making flooding survive crashes and losses.
