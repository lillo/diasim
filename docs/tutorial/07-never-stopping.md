# 7. Never stopping

So far every run has ended by itself: when no event is left — no message in
flight, no timer armed — the simulator stops. Reliable flooding breaks this.
If a node crashes **permanently**, its neighbours never receive its `ACK`,
and they retransmit to it every 11 time units, forever: the run never ends.

This is not a bug of the algorithm. In an asynchronous system a node cannot
tell a neighbour that crashed permanently from one that is slow, or down
for a while and about to recover: giving up could leave a node that comes
back without the value. So the algorithm keeps trying, and it is up to whoever
runs the simulation to decide when to stop looking. In this lesson you learn
the two ways DIASIM bounds a run — the **horizon** and the **stop
condition** — and how to choose them so that the run still tells the truth.

The code is in
[`examples/tutorial/lesson07/`](../../examples/tutorial/lesson07): the
algorithm is the one of lesson 6, unchanged; `main.go` runs it on a ring of
six nodes, with unit delays, in four ways.

## The horizon

The horizon is the simplest bound: a time after which nothing happens.

```go
cfg.Failures = core.Schedule{{Node: "N2", At: 1}} // N2 crashes permanently
cfg.MaxTime = 200
```

`SimConfig.MaxTime` is the horizon: the simulator processes the events up to
time 200, and the events scheduled after it are not processed; the run ends
there. It is the one bound that always works, whatever the algorithm does,
and it means the same for any number of nodes. Every run that may not end
by itself needs it.

After the run, `sim.EndReason()` says why it ended:

| `EndReason()` | The run ended because |
|---|---|
| `""` | no event was left: the run ended by itself |
| `"max time"` | it reached the horizon |
| `"stopped: StopWhen"` | the stop condition held (see below) |

`main` prints, for each run, when and why it ended, how many messages were
sent, and the nodes missing the value and down at the end:

```
horizon       : ended at t=200 (max time), 45 messages, missing [N2], down [N2]
```

The value reached every node but N2 in a few time units, but the run went
on until t=200: N1 and N3 retransmitted to N2 every 11 time units, 35 of the
45 messages. Everything after the first few time units was wasted.

How long should the horizon be? Long enough for the algorithm to do its job
under the failures you inject — here, a few retransmission intervals after
the last recovery — and no longer, since every time unit costs events. A
horizon too short is worse than a horizon too long: it cuts runs that would
have succeeded, and they look like failures.

## The stop condition

A stop condition ends the run as soon as the job is done. It is a function
that looks at the simulator and says whether to stop:

```go
func everyLiveNodeDelivered(ids []core.NodeID) func(*core.Simulator) bool {
	return func(sim *core.Simulator) bool {
		for _, id := range ids {
			if !sim.IsCrashed(id) && len(outputs.Deliver.Values(sim, id)) == 0 {
				return false
			}
		}
		return true
	}
}
```

```go
cfg.StopWhen = everyLiveNodeDelivered(ids)
```

`SimConfig.StopWhen` takes a function `func(*core.Simulator) bool`. The
simulator calls it after every instant — after it has processed all the
events of a time — and ends the run as soon as it returns true. The function
may read the simulator (outputs, `IsCrashed`, oracles) but must not change
it.

`everyLiveNodeDelivered` is not itself the stop condition: it *builds* one.
It takes the list of nodes and returns a function that remembers it — a Go
*closure*. This is the usual way to give a stop condition the parameters it
needs, since `StopWhen` only passes the simulator.

With it, the run ends as soon as every node that is up has delivered:

```
stop condition: ended at t=3 (stopped: StopWhen), 10 messages, missing [N2], down [N2]
```

The same outcome as with the horizon alone — every node but N2 has the value
— at t=3 and with 10 messages instead of 45. The horizon stays in the
configuration all the same: if the condition never held, because of a bug,
or because some live node can never get the value, the horizon would still
end the run. **The stop condition makes runs short; the horizon makes them
finite.** Use both.

## A stop condition that stops too early

A stop condition is checked on the state of the run *now*: it cannot know
what will happen later. `everyLiveNodeDelivered` skips the nodes that are
down now, and that is right only if they stay down. The third run of `main`
shows what happens when they do not: N2 is down only from t=1 to t=30, and
the stop condition is the same.

```
trap          : ended at t=3 (stopped: StopWhen), 10 messages, missing [N2], down [N2]
```

Step by step:

1. At t=3 every node but N2 has the value. N2 is down, so
   `everyLiveNodeDelivered` skips it, returns true, and the run stops.
2. Had the run gone on, N2 would have recovered at t=30 and received the
   value at the next retransmission. Nobody sees it: after the stop, nothing
   happens.
3. Now check validity under crashes as in lesson 6: every node that is up
   *at the end* must have delivered. At the end — t=3 — N2 is down, so the
   check skips it, and the run passes.

The run passes the check, but it has not checked what matters: that N2,
once it recovers, gets the value. It stopped before that could happen, or
fail to happen. A run that stops too early can make any algorithm look
correct — even one that would never send the value to N2.

The rule: a stop condition must hold only when nothing that matters can
change any more. A node that is down may recover, so it still matters; the
condition must wait for it too. With crashes that end, that is when *every*
node has delivered:

```go
func everyNodeDelivered(ids []core.NodeID) func(*core.Simulator) bool {
	return func(sim *core.Simulator) bool {
		return len(missing(sim, ids)) == 0
	}
}
```

```go
cfg.StopWhen = everyNodeDelivered(ids)
```

```
every node    : ended at t=35 (stopped: StopWhen), 17 messages, missing [], down []
```

N2 recovers at t=30, N1 retransmits to it at t=34, and at t=35 every node
has the value: now the run has seen everything. With a node down
permanently, `everyNodeDelivered` never holds, and the horizon ends the run.
This is right too: the simulator cannot know that the node will never come
back — just as the algorithm cannot.

## Asking the nodes

There is a third way to end a run: the nodes themselves can say that they
are done. A node calls `n.RequestStop()`, and with
`SimConfig.StopOnRequest: true` the run ends after the instant in which every
node that is up has asked. It suits algorithms whose nodes know when they
have finished — a node that has decided, in a consensus algorithm. Reliable
flooding is not one of them: a node with the value cannot know whether a
neighbour that does not answer will ever need it.

## Tests

`main_test.go` checks the four runs: `TestHorizon`, that with N2 down
permanently the run ends at the horizon, with only N2 missing the value;
`TestStopCondition`, that the stop condition ends it before t=10 with the
same outcome; `TestStopTooEarly`, that `everyLiveNodeDelivered` stops while
N2 is down, and `everyNodeDelivered` only after N2 has recovered and
delivered.

## Exercises

1. Remove `MaxTime` from the first run (and keep the stop condition out).
   What happens? Stop it with Ctrl-C, and add the horizon back.
2. With the horizon only, how many messages does the run send with
   `MaxTime: 1000`? How does the count grow with the horizon, and why?
3. Make the algorithm give up: a node stops retransmitting to a neighbour
   after 3 attempts. Does the first run end by itself now? Find a schedule
   where this version breaks validity under crashes.
4. Write a stop condition that holds when every node has delivered *and* no
   node has a pending acknowledgement. Use an oracle (lesson 3) to read
   `pending`. When does the fourth run end now?

Next: [8. A Byzantine node](08-a-byzantine-node.md) — a node that does not
crash, but lies.
