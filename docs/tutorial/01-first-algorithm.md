# 1. A first algorithm

In this lesson you write **naive flooding** and run it once.

The problem is the following: one node, the initiator, has a value and
wants to broadcast it to every node of the network. The strategy of
flooding is simple: the initiator sends the value to its neighbours; every
node, the first time it receives the value, *delivers* it to the
application layer and forwards it to its own neighbours. On a connected
network without crashes or adversaries, the value reaches every node.

The cost of the algorithm is O(m) messages, where m is the number of links
of the network: the value crosses each link at most once in each direction
(exactly 2m − (n − 1) messages with n nodes, as lesson 3 checks).

The complete code is in
[`examples/tutorial/lesson01/main.go`](../../examples/tutorial/lesson01/main.go).

## Nodes react to events

In the model of computation DIASIM uses, a node does nothing on its own: it
**reacts to events**. An event is the start of the node, the arrival of a
message, or the firing of a timer. When an event occurs, the node updates
its state, perhaps sends messages, and waits for the next event.

For this reason, an algorithm — the behaviour of a node — is defined by
what the node does in reaction to each kind of event. In DIASIM it is
written as three *handlers*: functions the simulator calls when an event
occurs during the execution, one for each kind of event.

```go
OnStart(n *core.Node)                 // the node starts
OnMessage(n *core.Node, m core.Message) // a message arrives
OnTick(n *core.Node)                  // a timer fires
```

A handler expresses the local reaction of a node to an event: the node
updates its state, perhaps sends messages, and returns. The execution is
asynchronous: the simulator decides when each event happens, and the node
has no control over delays and timing.

## The message

Flooding has a single kind of message, which carries the value:

```go
type Msg struct{ Value any }
```

A message can be any Go value. Once sent, it must not be modified: the
simulator hands the same value to the receiver, so it may be shared among
several nodes.

## Configuration and state

To implement an algorithm, it suffices to define a Go `struct` that
implements the three handlers. For flooding:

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

This declares a boolean variable `received` that every node can refer to.
The declaration is shared among the nodes, the value is not: every node has
its own value of the variable `received`. A node `n` reads its value with
`received.Get(n)` and
changes it with `received.Set(n, v)`. To understand how this is possible,
imagine that DIASIM keeps a table with a row per node and a column per
variable: `received` names a column, and `received.Get(n)` reads the cell
in the row of node `n`:

```
        received
N0      true
N1      true
N2      false
```

That is why every `Get` and `Set` takes the node as a parameter. Note that
the state must never go in a field of the `Flood` structure: a field
`received bool` would be one cell for the whole run, so the first node to
receive the value would set it, and
every other node would think it already had it.

## The handlers

Now we define the behaviour of each node by implementing the handlers of
the `Flood` struct. When a node starts, the simulator calls `OnStart` on
it, with a pointer `n` to the node. A node gets its own identifier with
`n.ID()`. If the node is the initiator, it delivers the value to the
application layer and starts the broadcast:

```go
func (a *Flood) OnStart(n *core.Node) {
	if n.ID() == a.Initiator {
		a.deliver(n, a.Value)
		n.Broadcast(Msg{Value: a.Value})
	}
}
```

`n.Broadcast` sends the message to every neighbour of `n`. When a message
arrives at a node, the simulator calls `OnMessage`, passing a pointer to the
node and the message as parameters:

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

The method first extracts the content of the message: `m.Payload` has type
`any`, so a type assertion, `m.Payload.(Msg)`, gets back the `Msg` that was
sent (`ok` is false if the message is of another kind). Then it checks
whether the node has already received the value; if not, it delivers the
value and broadcasts it to its neighbours except the sender. The field
`m.From` is the sender, and the call `Broadcast(msg, m.From)` sends to every
neighbour except the ones listed after the message.

Flooding uses no timers, so `OnTick` does nothing and its body is empty:

```go
func (a *Flood) OnTick(n *core.Node) {}
```

It must be defined all the same: a type is an algorithm only if it has all
three handlers.

## Outputs

What the algorithm *produces* — here, the value each node delivers — is
declared as an **output**. Both handlers deliver the received value through
a small helper method of `Flood`, which marks the value as received and
emits it:

```go
func (a *Flood) deliver(n *core.Node, v any) {
	received.Set(n, true)
	outputs.Deliver.Emit(n, v)
}
```

`outputs.Deliver` comes from package `github.com/lillo/diasim/pkg/outputs`, which declares
the common outputs of distributed algorithms (deliveries, decisions,
leaders, commits); `Emit(n, v)` records that node `n` produced the value
`v`, at the current time. Outputs are what you check in tests and measure
in experiments:
the observable behaviour of the algorithm, whatever variables it uses
inside. `Deliver` is a *once* output: a node that delivers twice is reported
as a violation.

## Running a simulation

An algorithm only defines the behaviour of each node. To run it you need
the nodes, a network connecting them (a topology), and a simulator.

First, the nodes. A node has a name, which you choose, and an identifier,
a `core.NodeID`, which the simulator assigns. Names are for people,
identifiers for the program: the algorithm and the simulator work with
identifiers, the trace prints names. The function `core.Numbered` builds
nodes whose names have a common prefix:

```go
nodes := core.Numbered("N", 6) // N0 ... N5
```

`nodes.ID("N0")` turns a name into its identifier, and `sim.Name(id)`,
once the simulator exists, an identifier into its name. Do not count on
the value of an identifier: get it from a name, or from `nodes.All()`, the
identifiers of all the nodes in their order. The one value with a meaning
is the zero value, `core.NoNode`, which is no node: an identifier that was
never set.

The simulation is described by a `core.SimConfig`, whose fields say what to
simulate and how, and it is created with the function `core.New`:

```go
sim := core.New(core.SimConfig{
	Nodes:     nodes,
	Topology:  topology.Ring(nodes),
	Algorithm: &Flood{Initiator: nodes.ID("N0"), Value: "hello"},
	Delay:     &core.SeededDelay{Min: 1, Max: 5},
	Seed:      1,
	LogOutput: io.Discard,
})
```
In the code above:

- `Nodes` are the nodes of the simulation.
- `Topology` is the network topology: who can communicate with whom.
  Package `github.com/lillo/diasim/pkg/topology` provides the most common topologies: here
  `topology.Ring(nodes)`, a ring where each node is connected to the previous
  and the next one (and N5 to N0); there are also `topology.Line` and
  `topology.FullMesh`.
- `Algorithm` is the code every node runs, with its configuration: here N0
  is the initiator, and broadcasts the value `"hello"`. It is a pointer,
  `&Flood{...}`, because the handlers are defined on `*Flood`.
- `Delay` specifies the communication delays. Time in DIASIM is logical,
  in integer units; `SeededDelay{Min: 1, Max: 5}` draws a delay between 1
  and 5 units for each message.
- `Seed` initializes the random number generator the simulator uses for its
  random choices, such as the delays: the same seed gives exactly the same
  run, every time.
- `LogOutput` specifies where the trace of the run is written; `io.Discard`
  turns it off for now (it is the subject of lesson 2).

Every other field of `SimConfig` has a default: no failures, no adversary.

Finally, we run the simulation:

```go
steps := sim.Run()
```

`Run` executes the simulation until no event is left, and returns the
number of events processed (the *steps*). After `Run`, the simulator can be
asked what happened. `outputs.Deliver.Last(sim)` returns, for each node,
the last value it delivered, by identifier, and `core.ByName` replaces the
identifiers with the names, to print it; `sim.Emissions(id)` lists every
output of node `id`, with the time it was produced:

```go
fmt.Println("delivered:", core.ByName(sim, outputs.Deliver.Last(sim)))
for _, id := range nodes.All() {
	for _, e := range sim.Emissions(id) {
		fmt.Printf("  %s delivered %v at t=%d\n", sim.Name(e.Node), e.Value, e.Time)
	}
}
```

`nodes.All()` is the list of all the identifiers.

## Run it

```bash
go run ./examples/tutorial/lesson01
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

1. Run it on a line (`topology.Line(nodes)`) and on a full mesh
   (`topology.FullMesh(nodes)`). When does the last node deliver?
2. Change `Seed` and run it twice with each seed. What changes, what does
   not?
3. Make the initiator `N3`. Which configuration field did you change, and
   why did no handler need to change?

Next: [2. Reading a trace](02-reading-a-trace.md) — what happened in
between.
