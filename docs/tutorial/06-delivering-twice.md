# 6. Delivering twice

In lesson 5 you discovered that a crash erases the internal state of a
node, namely its variables: a restarted initiator no longer knows it has
delivered, and delivers again; a node that crashes while waiting for an
acknowledgement forgets the value and whom it was waiting for, and its
neighbour may never get the value.

These problems are quite common. The last part of the program of lesson 5
runs its algorithm on 100 seeds, with a quarter of the nodes crashing once
and 10% of the messages lost, and counts the runs with a node that delivers
twice:

```
line:  31 runs out of 100 with a node that delivers twice
ring:  45 runs out of 100 with a node that delivers twice
mesh: 100 runs out of 100 with a node that delivers twice
```

Any node can deliver twice, not only the initiator. Here is how, step by
step:

1. N1 receives the value from N0, delivers it, and sends its `ACK` back to
   N0.
2. The `ACK` is lost: the network loses it, or N0 is down when it arrives.
   N0 still has N1 in `pending`.
3. N1 crashes and restarts: the crash erased its variables, so `received`
   is false.
4. N0's timer fires, and N0 sends the value to N1 again.
5. N1 finds `received` false, and delivers the value a second time.

The more neighbours a node has, the more of them may still be
retransmitting to it when it restarts: on the full mesh every node has
eleven, and it happens in every run.

In this lesson you fix both problems with **stable storage**: variables
that survive a crash, as data written to disk survives the reboot of a
computer.

The code is in
[`examples/tutorial/lesson06/`](../../examples/tutorial/lesson06).

## Stable variables

DIASIM has two kinds of variables:

- **volatile**, declared with `core.NewVar` or `core.NewVarWith`: they are
  kept in the node's memory, and erased by a crash. When the node restarts,
  they are back to their initial value. All the variables so far were
  volatile.
- **stable**, declared with `core.NewStableVar` (or `core.NewStableVarWith`,
  with an initial value): they are kept on the node's stable storage, and
  unchanged by a crash. When the node restarts, they hold what they held
  before.

They are used in the same way, with `Get` and `Set`. A value written to a
stable variable stays there, across any number of crashes, until the next
`Set` changes it.

## What to keep

Stable storage is expensive in a real system, so an algorithm keeps on it
only what it needs. The question to ask is: *what must a node remember, to
keep the promises it made before the crash?*

- `received`: the node has delivered. Delivering is a promise to the
  application, which has already seen the value; forgetting it means
  delivering twice. It must be stable.
- `value`: what the node delivered. A node that has delivered must be able
  to pass the value on, also after a restart. It must be stable.
- `pending`: the neighbours that have not acknowledged yet. It can stay
  volatile: after a restart, the node does not know who acknowledged, but it
  can simply send the value to every neighbour again. A neighbour that
  already has it acknowledges and ignores the copy.

```go
var (
	received = core.NewStableVar[bool]("received")
	value    = core.NewStableVar[any]("value")
	pending  = core.NewVarWith("pending", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
)
```

## Starting again

A node that restarts runs `OnStart`, as at the start of the run. In lesson
5, `OnStart` did something only for the initiator; now it must also handle a
node that restarts with the value:

```go
func (a *Flood) OnStart(n *core.Node) {
	if n.ID() == a.Initiator && !received.Get(n) {
		a.deliver(n, a.Value)
	}
	if received.Get(n) {
		a.forward(n, core.NoNode)
	}
}
```

- The initiator delivers only if it has not delivered yet. At the start of
  the run `received` is false, and it delivers; after a restart `received`
  is still true, and it does not deliver again.
- A node that has the value — the initiator, or any node restarting after
  it delivered — sends it to every neighbour (`core.NoNode` excludes nobody), and
  waits for their acknowledgements. At the start of the run, only the
  initiator has the value, so this is the broadcast of lesson 5; after a
  restart, it resumes the retransmissions the crash cancelled.

The rest of the algorithm does not change.

## Run it

`main` runs the two counterexamples of lesson 5, then the random failures:

```bash
go run ./examples/tutorial/lesson06
```

The first run crashes the initiator at t=1 and recovers it at t=3:

```
t=0    INFO  OUTPUT         N0         deliver=hello
...
t=1    WARN  NODE_CRASH     N0         node crashed
t=1    INFO  MSG_DELIVER    N1         from=N0 payload=FLOOD(hello)
t=1    INFO  OUTPUT         N1         deliver=hello
t=2    WARN  MSG_DROP       N0         from=N1 reason=node crashed
...
t=3    INFO  NODE_RECOVER   N0         node recovered
t=3    INFO  NODE_START     N0         node initialised
...
t=4    INFO  MSG_DELIVER    N1         from=N0 payload=FLOOD(hello)
t=5    INFO  MSG_DELIVER    N0         from=N1 payload=ACK
...
missing: []
violations: []
```

N1's `ACK` arrives at t=2, while N0 is down, and is dropped. At t=3 N0
restarts: `received` is still true, so no second `OUTPUT`, and N0 sends the
value to N1 again; N1 ignores the copy, acknowledges it, and N0 stops
waiting.

The second run is the scenario of lesson 5 where N3, N4 and N5 never got the
value: N3 is down from t=2 to t=20, and N2 crashes at t=5 and recovers at
t=6. The program prints the trace of this run too; here are the lines about
N2 and N3:

```
t=2    INFO  OUTPUT         N2         deliver=hello
t=3    WARN  MSG_DROP       N3         from=N2 reason=node crashed
t=5    WARN  NODE_CRASH     N2         node crashed
t=6    INFO  NODE_RECOVER   N2         node recovered
t=6    INFO  NODE_START     N2         node initialised
t=7    WARN  MSG_DROP       N3         from=N2 reason=node crashed
t=17   INFO  TIMER_FIRE     N2         timer=retry
t=18   WARN  MSG_DROP       N3         from=N2 reason=node crashed
t=20   INFO  NODE_RECOVER   N3         node recovered
t=28   INFO  TIMER_FIRE     N2         timer=retry
t=29   INFO  MSG_DELIVER    N3         from=N2 payload=FLOOD(hello)
t=29   INFO  OUTPUT         N3         deliver=hello
```

N2 restarts at t=6 with the value, sends it to its neighbours again, and
keeps retransmitting to N3 until N3, up since t=20, gets it at t=29. Then the
value goes on to N4 and N5.

Last, the random failures:

```
line:   0 runs out of 100 break validity or no duplication
ring:   0 runs out of 100 break validity or no duplication
mesh:   0 runs out of 100 break validity or no duplication
```

`withFailures`, in `main.go`, adds to a configuration the failures used
above: a `core.FailureConfig` with a quarter of the nodes crashing once, and
`network.Bernoulli{P: 0.1}`.

## Tests

`main_test.go` turns the two counterexamples of lesson 5 into tests that
expect no node to miss the value and no violation
(`TestRestartedInitiatorDeliversOnce`, `TestCrashErasesWhatANodeWaitsFor`).
`TestRandomFailures` checks the whole specification under crashes and
losses on 300 runs:

```go
for _, id := range nodes.All() {
	if !sim.IsCorrect(id) {
		continue
	}
	if got := outputs.Deliver.Values(sim, id); len(got) == 0 || got[0] != "hello" {
		t.Fatalf("%s, seed %d: %s delivered %v", net.name, seed, sim.Name(id), got)
	}
}
if v := sim.Violations(); len(v) > 0 {
	t.Fatalf("%s, seed %d: %v", net.name, seed, v)
}
```

Validity under crashes is checked on the nodes that are up at the end
(`sim.IsCorrect`): each must have delivered, and what it delivered first
must be the initiator's value. No duplication is checked by
`sim.Violations()`, which reports a second delivery of the *once* output
`Deliver`.

`TestRestartCost` measures what a restart costs: N3 crashes after the value
has gone by, and when it restarts it sends the value to its two neighbours
again, and they acknowledge it — 4 messages more than the run without the
crash. This is the price of keeping `pending` volatile.

## The cost of remembering

The algorithm now keeps on stable storage only two variables, written once,
when the node delivers. The alternative — `pending` stable as well — would
save the messages of a restart, but would write to stable storage at every
`ACK`. Which is better depends on how often nodes crash and how slow stable
storage is; here, with crashes rare, a few messages at each restart are the
cheaper choice.

There is also a cost in time. In the second run, N3 recovers at t=20 but
gets the value only at t=29, at N2's next retransmission: a restarted node
waits passively for its neighbours. `examples/broadcast/ackflood` adds a
message for this: a node that restarts without the value broadcasts
`HELLO`, and a neighbour that has the value answers at once.

## What is still wrong

Every crash so far ended with a recovery. Suppose instead that N2 crashes at
t=1 and never recovers. N1 sends it the value and adds it to `pending`; N2,
being down, never acknowledges, so N2 stays in `pending` forever, and N1's
timer `retry` keeps firing every 11 time units, each time sending the value
to N2 again. The same happens to N2's other neighbour. A run ends only when
no event is left, and here there is always a timer armed: the run never
ends.

The algorithm cannot do better: N1 cannot tell a neighbour that crashed for
good from one that is down for a while and will come back, and if it gave
up, a neighbour that comes back would never get the value. The run must be
stopped from outside. Lesson 7 shows how.

## Exercises

1. Reproduce the table at the start of this lesson: run lesson 5's
   algorithm with `withFailures`, and count the runs where
   `sim.Violations()` is not empty. Which nodes deliver twice?
2. Make `value` volatile again, and keep `received` stable. Which test
   fails, and why?
3. Make `pending` stable too (`core.NewStableVarWith`). Is `TestRestartCost`
   still right? What would you change in `OnStart`?
4. Add `HELLO`: a node that restarts without the value sends a `Hello{}` to
   its neighbours, and a neighbour that has the value sends it. When does N3
   deliver now, in the second run?

Next: [7. Never stopping](07-never-stopping.md) — a node that never comes
back, and how to bound a run.
