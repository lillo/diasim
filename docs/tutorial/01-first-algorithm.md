# 1. A first algorithm

In this lesson you write **naive flooding** and run it once. One node, the
initiator, has a value to broadcast to everyone. It sends the value to its
neighbours; every node, the first time it receives the value, *delivers* it
(it is now known there) and forwards it to its own neighbours. On a
connected network the value reaches every node.

The complete code is in [`tutorial/lesson01/main.go`](../../tutorial/lesson01/main.go).

## Nodes react to events

In DIASIM an algorithm is the code each node runs, written as three
*handlers*: functions the simulator calls when something happens to a node.

```go
OnStart(n *core.Node)                 // the node starts
OnMessage(n *core.Node, m core.Message) // a message arrives
OnTick(n *core.Node)                  // a timer fires
```

A handler never waits and never loops on the network: it reacts to one
event, updates the node's state, perhaps sends messages, and returns. The
simulator decides when each event happens.

## The message

Flooding has a single kind of message, which carries the value:

```go
type Msg struct{ Value any }
```

A message can be any Go value. Once sent, it must not be modified: the
simulator hands the same value to the receiver.

## Configuration and state

The algorithm is a Go type that implements the three handlers:

```go
type Flood struct {
	Initiator core.NodeID // the node that broadcasts
	Value     any         // what it broadcasts
}
```

Its fields are the **configuration**: the same for every node. There is a
single `Flood` value for the whole simulation, shared by all the nodes.

Each node also needs its own **state**: has it already received the value?
State is kept in *variables* declared once, outside the type:

```go
var received = core.NewVar[bool]("received")
```

The declaration is shared, the value is not: every node has its own value
of `received`. Picture a table with a row per node and a column per
variable; `received` names a column, and `received.Get(n)` reads the cell
in the row of node `n`:

```
        received
N0      true
N1      true
N2      false
```

That is why every `Get` and `Set` takes the node. And that is why state must
never go in a field of `Flood`: a field `received bool` would be one cell
for the whole run — the first node to receive the value would set it, and
every other node would think it already had it.

## The handlers

The initiator starts the broadcast:

```go
func (a *Flood) OnStart(n *core.Node) {
	if n.ID() == a.Initiator {
		a.deliver(n, a.Value)
		n.Broadcast(Msg{Value: a.Value})
	}
}
```

`n.Broadcast` sends the message to every neighbour of `n`. Every other node
waits for the value:

```go
func (a *Flood) OnMessage(n *core.Node, m core.Message) {
	msg, ok := m.Payload.(Msg)
	if !ok || received.Get(n) {
		return // not ours, or already received: ignore it
	}
	a.deliver(n, msg.Value)
	n.Broadcast(msg, m.From) // to every neighbour but the sender
}
```

`m.From` is the sender; `Broadcast(msg, m.From)` sends to every neighbour
except the ones listed. Flooding uses no timers, so `OnTick` does nothing.

## Outputs

What the algorithm *produces* — here, the value each node delivers — is
declared as an **output**:

```go
func (a *Flood) deliver(n *core.Node, v any) {
	received.Set(n, true)
	outputs.Deliver.Emit(n, v)
}
```

`outputs.Deliver` comes from package `diasim/pkg/outputs`, a small
vocabulary shared by the algorithms (deliveries, decisions, leaders,
commits). Outputs are what you check in tests and measure in experiments:
the observable behaviour of the algorithm, whatever variables it uses
inside. `Deliver` is a *once* output: a node that delivers twice is reported
as a violation.

## Running a simulation

A simulation is described by a `core.SimConfig` and run by a
`core.Simulator`:

```go
ids := core.IDs("N", 6) // N0 ... N5
sim := core.New(core.SimConfig{
	Nodes:     ids,
	Topology:  topology.Ring(ids),
	Algorithm: &Flood{Initiator: "N0", Value: "hello"},
	Delay:     &core.SeededDelay{Min: 1, Max: 5}, // every message takes 1 to 5 time units
	Seed:      1,
	LogOutput: io.Discard, // no trace for now (lesson 2)
})
steps := sim.Run()
```

- `Topology` says who can send to whom: here a ring, each node connected to
  the previous and the next one.
- Time in DIASIM is logical, in integer units. `Delay` decides how long each
  message travels: `SeededDelay` draws a delay between 1 and 5 for each
  message.
- `Seed` fixes those random choices: the same seed gives exactly the same
  run, every time.

After `Run`, the simulator can be asked what happened:

```go
fmt.Println("delivered:", outputs.Deliver.Last(sim))
for _, id := range ids {
	for _, e := range sim.Emissions(id) {
		fmt.Printf("  %s delivered %v at t=%d\n", e.Node, e.Value, e.Time)
	}
}
```

## Run it

```bash
go run ./tutorial/lesson01
```

```
delivered: map[N0:hello N1:hello N2:hello N3:hello N4:hello N5:hello]
  N0 delivered hello at t=0
  N1 delivered hello at t=3
  N2 delivered hello at t=6
  N3 delivered hello at t=8
  N4 delivered hello at t=9
  N5 delivered hello at t=5
events: 13 - ended at t = 13
```

The value went both ways around the ring: N1, N2, N3 got it clockwise, N5
and N4 counter-clockwise. The run ended at t=13 because no event was left:
every node had the value, and the last copies were ignored.

## Exercises

1. Run it on a line (`topology.Line(ids)`) and on a full mesh
   (`topology.FullMesh(ids)`). When does the last node deliver?
2. Change `Seed` and run it twice with each seed. What changes, what does
   not?
3. Make the initiator `N3`. Which configuration field did you change, and
   why did no handler need to change?

Next: [2. Reading a trace](02-reading-a-trace.md) — what happened in
between.
