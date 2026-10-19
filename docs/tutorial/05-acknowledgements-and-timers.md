# 5. Acknowledgements and timers

In lesson 4 we found where naive flooding fails: every node sends the value
once on each link, and if that message is lost — dropped because the
receiver is down, or lost by the network — nobody sends it again. In this
lesson you make flooding **reliable** against these failures: every node
delivers the value even if messages are lost, and even if nodes are down
when the value propagates, as long as the nodes that are up at the end form
a connected network. (What a crash erases inside a node is another problem,
left for the next lesson: see "What is still wrong" at the end.)

The strategy is the one of every reliable protocol, TCP included: **send a
message, wait for an acknowledgement, and send it again if the
acknowledgement does not come**.

- When a node forwards the value to a neighbour, it waits for that
  neighbour's `ACK`.
- A node that receives the value acknowledges it, every time, also if it
  already has the value.
- Periodically, a node sends the value again to every neighbour that has not
  acknowledged it yet.

A lost message is sent again; a node that was down receives the value at the
first retransmission after it recovers. Without failures, the cost doubles:
every message of naive flooding is matched by an `ACK`, 2(2m − (n − 1))
messages in all. Every failure adds retransmissions.

The code is in
[`examples/tutorial/lesson05/`](../../examples/tutorial/lesson05). The
algorithm is a simpler version of
[`examples/broadcast/ackflood`](../../examples/broadcast/ackflood), which
also solves the problems this lesson leaves open.

## Two kinds of message

The value travels inside a `Msg` struct, as before; the acknowledgement is a
new message, represented as a struct with no content:

```go
type Msg struct{ Value any }
type Ack struct{}
```

Since they are two different Go types, `OnMessage` tells them apart with a
**type switch**, which generalises the type assertion of lesson 1:

```go
switch msg := m.Payload.(type) {
case Msg:
	// msg is the Msg
case Ack:
	// msg is the Ack
}
```

In each `case`, `msg` has the type of that case. A payload of any other type
matches no case, and is ignored.

## The state

A node now needs further state in addition to `received`:

```go
var (
	received = core.NewVar[bool]("received")
	value    = core.NewVar[any]("value")
	pending  = core.NewVarWith("pending", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
)
```

- `value` is the value the node received: we must send it again, so we must
  record it.
- `pending` is the set of neighbours that have not acknowledged the value
  yet, represented as a map from node IDs to `true`. Its type is
  `map[core.NodeID]bool`, and it is declared with `core.NewVarWith`, which
  takes, besides the name, a function that builds the initial value. A map
  must be created before it can be written, and each node needs its own:
  the function is called once for each node, the first time the node reads
  the variable (and again after a restart, since a crash erases the
  variables).

`pending.Get(n)` returns the node's own map, and the map can be changed in
place: `pending.Get(n)[nb] = true` adds `nb` to the set,
`delete(pending.Get(n), nb)` removes it. There is no need to `Set` it again.

## Timers

To retransmit, a node must act when *no* message arrives: something must
wake it up after a while. This is a **timer**: an alarm that a node can
start and stop, and that raises an event when it fires. When a timer fires,
the simulator calls the node's `OnTick` handler, the third handler of
lesson 1.

A timer is declared once, like a variable, and every node has its own:

```go
var retry = core.NewTimer("retry")
```

A node uses it in its handlers:

- `retry.Start(n, d)` arms it to fire once, `d` time units from now;
- `retry.Every(n, d)` arms it to fire every `d` units, until it is stopped;
- `retry.Stop(n)` stops it;
- `retry.Pending(n)` says whether it is armed;
- in `OnTick`, `retry.Fired(n)` says whether it is this timer that fired:
  an algorithm with several timers has a single `OnTick`, and asks each
  timer in turn.

A timer belongs to its node: a crash cancels all the timers of the node,
and the node restarts with none.

## The handlers

We adapt the code that forwards the value: forwarding now means sending and
remembering whom to wait for. A helper does both, and arms the
retransmissions:

```go
func (a *Flood) forward(n *core.Node, except core.NodeID) {
	for nb := range n.Neighbors() {
		if nb != except {
			n.Send(nb, Msg{Value: value.Get(n)})
			pending.Get(n)[nb] = true
		}
	}
	if len(pending.Get(n)) > 0 {
		retry.Every(n, RetryInterval)
	}
}
```

`n.Neighbors()` lists the node's neighbours, and `n.Send(nb, msg)` sends a
message to one of them: `Broadcast` of lesson 1 is a `Send` to each
neighbour. The initiator calls `forward(n, core.NoNode)` in `OnStart`
(`core.NoNode`, "no node", excludes nobody); a node that receives the value
for the first time calls
`forward(n, m.From)`:

```go
func (a *Flood) OnMessage(n *core.Node, m core.Message) {
	switch msg := m.Payload.(type) {
	case Msg:
		n.Send(m.From, Ack{}) // every copy, also a duplicate: its ACK may have been lost
		if received.Get(n) {
			return
		}
		a.deliver(n, msg.Value)
		a.forward(n, m.From)
	case Ack:
		delete(pending.Get(n), m.From)
		if len(pending.Get(n)) == 0 {
			retry.Stop(n) // everybody has it: no more retransmissions
		}
	}
}
```

A node acknowledges every copy of the value it receives, not only the first:
if its first `ACK` was lost, the sender keeps retransmitting, and only a new
`ACK` stops it. When the last pending neighbour acknowledges, the node stops
the timer.

When the timer fires, the node sends the value again to the neighbours still
pending:

```go
func (a *Flood) OnTick(n *core.Node) {
	if !retry.Fired(n) {
		return
	}
	for nb := range n.Neighbors() {
		if pending.Get(n)[nb] {
			n.Send(nb, Msg{Value: value.Get(n)})
		}
	}
}
```

It goes through `n.Neighbors()` and checks the map, instead of ranging over
the map directly: Go visits a map in a random order, and the order of the
sends decides which delay each message draws, so the run would not be
reproducible (lesson 3).

## How long to wait

The helper `forward` arms the timer with `retry.Every(n, RetryInterval)`:
how long should a node wait before sending the value again?

The timer must leave enough time for the value to reach the neighbour *and*
for the neighbour's `ACK` to come back: a **round trip**. If it fires
earlier, the node retransmits to a neighbour whose `ACK` is still on its
way. That is not wrong — the neighbour ignores the copy and acknowledges it
again — but it wastes messages. With our delays, each message takes at most
5 time units, so a round trip takes at most 10, and the interval is set just
above it, in `main.go`:

```go
const RetryInterval = 11
```

With 11, a node retransmits only when a message was really lost, or a node
was down. A shorter interval reacts faster to failures, and costs more
messages without them: choosing it is a trade-off, and it needs a bound on
the delays.

## Run it

`main` runs the crash of lesson 4, on the same line, with the new algorithm:

```bash
go run ./examples/tutorial/lesson05
```

```
t=1    WARN  NODE_CRASH     N2         node crashed
t=1    INFO  MSG_DELIVER    N1         from=N0 payload=FLOOD(hello)
t=1    INFO  OUTPUT         N1         deliver=hello
t=2    INFO  MSG_DELIVER    N0         from=N1 payload=ACK
t=2    WARN  MSG_DROP       N2         from=N1 reason=node crashed
t=10   INFO  NODE_RECOVER   N2         node recovered
t=10   INFO  NODE_START     N2         node initialised
t=12   INFO  TIMER_FIRE     N1         timer=retry
t=13   INFO  MSG_DELIVER    N2         from=N1 payload=FLOOD(hello)
t=13   INFO  OUTPUT         N2         deliver=hello
t=14   INFO  MSG_DELIVER    N1         from=N2 payload=ACK
t=14   INFO  MSG_DELIVER    N3         from=N2 payload=FLOOD(hello)
...
t=17   INFO  MSG_DELIVER    N4         from=N5 payload=ACK
t=26   INFO  SIM_END        SIMULATOR  steps=25
missing: []
```

Until t=10 the run is the one of lesson 4: the value to N2 is dropped. But
N1 is still waiting for N2's `ACK`, and at t=12 its timer fires
(`TIMER_FIRE`) and it sends the value again; N2, up since t=10, delivers it
and passes it on. Every node delivers. The run ends at t=26 and not at t=17
because the timers stopped earlier still had a deadline: when it comes, the
simulator discards it (a `TIMER_DISCARD` record, at level `DEBUG`).

The second part of `main` repeats the losses of lesson 4, on the same 100
seeds, and also counts the messages sent, with a helper `sends` that counts
the `MSG_SEND` records of the trace, as `TestMessagesPerLink` did in
lesson 3:

```
line:   0 runs out of 100 leave some node without the value,   25 messages per run
ring:   0 runs out of 100 leave some node without the value,   30 messages per run
mesh:   0 runs out of 100 leave some node without the value,  284 messages per run
```

No run misses the value. Without losses the line would cost
2(2·11 − 11) = 22 messages: the 3 more per run are the retransmissions and
their `ACK`s.

## Tests

The tests check two things: that the new algorithm fixes the failures of
lesson 4, and that it costs what we computed. `main_test.go` turns the
counterexample of lesson 4 around:
`TestCrashAtTheWrongTime` now expects no node to miss the value.
`TestLosses` checks validity and no duplication on 300 runs with losses, and
`TestCostWithoutFailures` checks that without failures the cost is exactly
2(2m − (n − 1)): no retransmission, which also checks that `RetryInterval`
is long enough. `TestCrashErasesWhatANodeWaitsFor` documents a limit, the
third problem below.

## What is still wrong

Our current solution leaves three problems open.

- **A restarted initiator delivers the value twice.** Crash N0 at t=1 and
  recover it at t=3: `OnStart` runs again, finds `received` false — the
  crash erased it — and delivers the value a second time. `sim.Violations()`
  reports `deliver output more than once`.
- **A node that crashes forgets who it was waiting for.** On a line
  topology, N3 is down from t=2 to t=20, so the value N2 sends it at t=2 is
  dropped; N2 would retransmit at t=13, but it crashes at t=5 and restarts at
  t=6 with empty variables: no value, no `pending`. N1 has N2's `ACK` and
  sends nothing more. Nobody sends the value to N3 again, and N3, N4 and N5
  never get it, although every node is up at the end
  (`TestCrashErasesWhatANodeWaitsFor`). Acknowledgements make flooding
  survive the failures of the network, not the losses of memory.
- **A node that never comes back is waited for forever.** Crash N2 at t=1
  with no recovery: N1 retransmits every 11 time units, and the run never
  ends. Do not try it without a bound: lesson 7 shows how to set one.

The first problem is not a rare accident. The last part of `main` runs the
algorithm on the same 100 seeds, with a quarter of the nodes crashing once,
at random, and recovering, and with 10% of the messages lost. It counts the
runs where some node delivers twice, with a helper `deliveredTwice`:

```
line:  31 runs out of 100 with a node that delivers twice
ring:  45 runs out of 100 with a node that delivers twice
mesh: 100 runs out of 100 with a node that delivers twice
```

The first two problems have the same cause: a crash erases the node's
variables. We address them in lesson 6, and the third in lesson 7.

## Exercises

1. Set `RetryInterval` to 3 and run `TestCostWithoutFailures`. How many
   messages are sent now, and why?
2. Remove the `ACK` to duplicates (send it only the first time). Find a seed
   with losses where the run never ends, and explain it. Bound the run with
   `MaxTime: 1000`.
3. With `P: 0.3`, how many messages per run does the line cost? Compare with
   naive flooding, which sends 11 and fails most of the time.
4. Remove `retry.Stop(n)`, and run `main` with `MaxTime: 500`. When does
   the run end, and why? What does it tell you about a timer armed with
   `Every`?

Next: [6. Delivering twice](06-delivering-twice.md) — what a crash erases, and
how to keep it.
