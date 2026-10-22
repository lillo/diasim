# 3. Testing an algorithm

To test an algorithm you implemented, looking at a trace, as in lesson 2,
does not suffice: a trace shows a single run, while you need to check the
algorithm systematically. This lesson shows how to **test** an algorithm in
DIASIM: write down what it is expected to do, and let the computer check it
automatically on many runs, every time the code changes.

The code is in
[`examples/tutorial/lesson03/`](../../examples/tutorial/lesson03): `main.go`
is the flooding of lesson 2 with two additions (a `config` function and an
oracle), and `main_test.go` contains the tests.

## What to check

A test needs to know what the right outcome is. For a distributed
algorithm, the expected outcome is stated as **properties** of its
observable behaviour (its outputs) under some **assumptions** about the
network. Together they are its specification, and they tell the tests what
to check on each run.

For flooding:

- **assumptions**: the network is connected, no message is lost, no node
  crashes, no node misbehaves;
- **validity**: every node delivers the initiator's value;
- **no duplication**: every node delivers at most once;
- **cost**: with n nodes and m links, exactly 2m − (n − 1) messages
  (lesson 1).

The properties concern the outputs of the algorithm, which the tests read
through `outputs.Deliver`: to check them, the tests do not need to inspect
the local state of the nodes (when they do, see "Oracles" below).

## Tests in Go

A Go test is a function in a file whose name ends in `_test.go`. Its name
starts with `Test`, and it takes a parameter `t *testing.T`, which it uses
to report failures:

```go
func TestSomething(t *testing.T) {
	if 1+1 != 2 {
		t.Errorf("1+1 = %d", 1+1) // reports a failure and goes on
	}
}
```

`t.Errorf` reports a failure and lets the test continue; `t.Fatalf` reports
it and stops the test. The command `go test` compiles the package, runs
every `Test` function, and prints which ones failed. Our tests live in
`examples/tutorial/lesson03/main_test.go`, in the same package as the
algorithm, so they can use its types, variables and functions.

## Preparing the runs

The tests run many simulations, which differ only in the topology and the
seed. To avoid repeating the whole `SimConfig` in every test, we write a
small helper in `main.go`: a function that returns the configuration of
lessons 1 and 2, with the topology and the seed as parameters. This is just
a convenience for these tests:

```go
func config(nodes core.Nodes, topo core.TopologyReader, seed int64) core.SimConfig {
	return core.SimConfig{
		Nodes:     nodes,
		Topology:  topo,
		Algorithm: &Flood{Initiator: nodes.ID("N0"), Value: "hello"},
		Delay:     &core.SeededDelay{Min: 1, Max: 5},
		Seed:      seed,
		LogOutput: io.Discard, // no trace: hundreds of runs
	}
}
```

The initiator is N0. The trace is discarded: a test
runs hundreds of simulations, and their traces are not needed unless one fails.

For the same reason, the test file lists the topologies to try, each with
a name to print in error messages:

```go
var networks = []network{
	{"ring", topology.Ring},
	{"line", topology.Line},
	{"mesh", topology.FullMesh},
}
```

Each entry holds a function that builds the topology from the list of
nodes, so the same entry serves any number of nodes.

## Many random runs

We test the algorithm on many runs because the same algorithm on the same
network can behave differently from one run to another: with other delays
the messages arrive in another order, and the nodes react to them in
another order. A bug may show up only in some of these orders. In DIASIM the
delays are drawn from the seed, so each seed gives a different order, and a
test that runs many seeds tries many orders.

The first test checks validity and no duplication on 450 runs: 3
topologies, 3 sizes, 50 seeds.

```go
func TestEveryNodeDeliversOnce(t *testing.T) {
	for _, net := range networks {                     // 3 topologies
		for _, size := range []int{2, 5, 12} {         // 3 sizes
			for seed := int64(1); seed <= 50; seed++ { // 50 seeds
				nodes := core.Numbered("N", size)
				sim := core.New(config(nodes, net.build(nodes), seed))
				sim.Run()
				for _, id := range nodes.All() {
					got := outputs.Deliver.Values(sim, id)
					if len(got) != 1 || got[0] != "hello" {
						t.Fatalf("%s, %d nodes, seed %d: %s delivered %v", net.name, size, seed, sim.Name(id), got)
					}
				}
				if v := sim.Violations(); len(v) > 0 {
					t.Fatalf("%s, %d nodes, seed %d: %v", net.name, size, seed, v)
				}
			}
		}
	}
}
```

Step by step:

1. The three nested loops choose a topology, a number of nodes and a seed.
   Each combination defines one simulation run.
2. `core.Numbered("N", size)` creates the nodes, `net.build(nodes)` the topology,
   and `config(...)` the configuration; `core.New` creates the simulator and
   `sim.Run()` runs it.
3. For every node, `outputs.Deliver.Values(sim, id)` returns the list of
   values the node delivered, in order. The properties ask for exactly
   one value, the initiator's: the list must have length 1 and contain
   `"hello"`. If it does not, `t.Fatalf` stops the test with a message that
   says which run and which node failed.
4. `sim.Violations()` lists the breaches of the semantics of the outputs
   that the simulator detected. `Deliver` is a *once* output, so a second
   delivery would appear here as a violation. The list must be empty.

When the test fails, its message names the topology, the size and the
seed: that run can be repeated exactly, with its trace on (lesson 2), to
see what went wrong. This is what determinism buys you: a failing test is
not a flaky one, it is a run you can replay as often as you need.

## Targeted runs

Random delays explore many orders, but not all of them, and not uniformly:
delays drawn between 1 and 5 make some orders frequent and others very
rare, and the extreme ones — where a bug often hides — may never happen.
On a ring, for instance, the direct message from N0 to N1 always arrives
by time 5, while the value going the long way round, through N5, N4, N3 and
N2, needs at least 5 hops: with these delays N1 never gets the value the
long way first.

So, next to the random runs, a good test suite has **targeted runs**:
scenarios built on purpose for the cases at the edge: the smallest network,
the longest path, one very slow link. Below is an example of the last one. A
delay model is any type with a `Delay` method, which says how long a message
from `from` to `to` travels:

```go
type slowLink struct {
	From, To core.NodeID
	Slow     int64
}

func (d slowLink) Delay(from, to core.NodeID, _ any) int64 {
	if from == d.From && to == d.To {
		return d.Slow
	}
	return 1
}
```

Every message takes 1 time unit, except on the link from `From` to `To`.
The test makes the link N0→N1 take 50:

```go
func TestSlowLink(t *testing.T) {
	nodes := core.Numbered("N", 6)
	cfg := config(nodes, topology.Ring(nodes), 1)
	cfg.Delay = slowLink{From: nodes.ID("N0"), To: nodes.ID("N1"), Slow: 50}
	sim := core.New(cfg)
	sim.Run()
	for _, id := range nodes.All() {
		if got := outputs.Deliver.Values(sim, id); len(got) != 1 || got[0] != "hello" {
			t.Fatalf("%s delivered %v", sim.Name(id), got)
		}
	}
	if e := sim.Emissions(nodes.ID("N1")); e[0].Time != 5 {
		t.Errorf("N1 delivered at t=%d, want 5 (the long way round)", e[0].Time)
	}
}
```

The configuration is the usual one, with the delay model replaced. Now the
value reaches N1 the long way round at time 5, and the direct message,
arriving at time 50, must be ignored: the test checks that every node still
delivers exactly once, and that N1 delivered at time 5. Such a test is
deterministic by construction: it does not depend on the seed.

## Oracles

The tests so far check the outputs, because the specification is stated on
the outputs. In this way, the same specification can be checked on any
algorithm that implements it. The flooding of this lesson, the reliable
flooding of lesson 5 and Bracha's algorithm of lesson 9 all emit
`outputs.Deliver`, thus the same test applies to all three. Such tests are
*black-box*: they ignore how the algorithm works internally.

Sometimes, though, a test needs to look inside a node, at state that is not
an output: to check an internal invariant, or to find out why a black-box
test fails. Such a test is *white-box*. An **oracle** is a function that
reads a node's variables after a run. `main.go` defines one:

```go
func Received(sim *core.Simulator, id core.NodeID) bool {
	return received.Get(sim.Inspect(id))
}
```

`sim.Inspect(id)` returns a `core.NodeView`, a read-only view of node `id`.
Variables are read on it with `Get`, as on a node: `Get` accepts both a
`*core.Node`, in a handler, and a `NodeView`, in an oracle: the oracle reads
the same variable as the algorithm, `received`. `Set` accepts only a
`*core.Node`, so an oracle cannot change the state of a node.

A view of a node that does not exist is empty, and `Get` on it returns the
zero value: `Received(sim, core.NoNode)`, or with the identifier of a node
of another run, is `false`, not an error.
`view.Exists()` tells the two cases apart.

An oracle is an ordinary Go function. DIASIM imposes no interface on it:
each algorithm has its own state, and each oracle is by design tied to the
implementation of its algorithm.

Where is the oracle defined? Take our flooding. The variable we want to
inspect is `received`, and it is *private*: in Go, a name that starts with a
lowercase letter is visible only inside its package. So the oracle that
reads it, `Received`, must be defined in the same package as the algorithm.
Its name starts with a capital letter, so it is *exported*: code in other
packages, such as an experiment, cannot read `received`, but can call
`Received`. The variable stays private, and the algorithm's package decides
what of its state can be observed from outside.

By convention, the oracles of the examples in
[`examples/`](../../examples) take the simulator and a node, or the list of
nodes, return a plain value, and are at the end of the file, after the
handlers.

The second test checks that the oracle and the outputs tell the same story:
a node has received the value exactly when it delivered it once.

```go
func TestOracleAgreesWithOutputs(t *testing.T) {
	nodes := core.Numbered("N", 6)
	sim := core.New(config(nodes, topology.Ring(nodes), 7))
	sim.Run()
	for _, id := range nodes.All() {
		if Received(sim, id) != (len(outputs.Deliver.Values(sim, id)) == 1) {
			t.Errorf("%s: oracle %v, outputs %v", sim.Name(id), Received(sim, id), outputs.Deliver.Values(sim, id))
		}
	}
}
```

The rule of thumb is: check the specification of the algorithm on the
outputs, and use oracles only for internal invariants and for debugging. A
test written on an oracle may break as soon as the implementation changes,
even if the algorithm still does what it promises.

## Checking the cost

The third test we consider checks the number of messages. The trace has a
`MSG_SEND` record for every message sent (lesson 2), and the simulator
counts the records of each kind: `sim.Count(core.KindMsgSend)` is the cost
of the run.

```go
func TestMessagesPerLink(t *testing.T) {
	for _, net := range networks {
		nodes := core.Numbered("N", 12)
		topo := net.build(nodes)
		links := 0
		for _, id := range nodes.All() {
			links += topo.Degree(id)
		}
		sim := core.New(config(nodes, topo, 3))
		sim.Run()
		sent := sim.Count(core.KindMsgSend)
		if want := links - (nodes.Len() - 1); sent != want {
			t.Errorf("%s: %d messages, want %d (%d directed links)", net.name, sent, want, links)
		}
	}
}
```

- `topo.Degree(id)` is the number of neighbours of a node. Summing it over
  all nodes counts every link twice, once from each end: the result,
  `links`, is 2m.
- `core.KindMsgSend` is the kind of the records of a send.
- The expected count is 2m − (n − 1): `links - (nodes.Len() - 1)`.

## Checking determinism

Lesson 2 claimed that the same seed always gives the same run. That is a
property too, and it can be tested:

```go
func TestDeterminism(t *testing.T) {
	nodes := core.Numbered("N", 8)
	trace := func(seed int64) string {
		sim := core.New(config(nodes, topology.Ring(nodes), seed))
		sim.Run()
		return fmt.Sprint(sim.Logger().Records())
	}
	if trace(5) != trace(5) {
		t.Error("two runs with seed 5 differ")
	}
	if trace(5) == trace(6) {
		t.Error("seeds 5 and 6 give the same execution: the delays should differ")
	}
}
```

`trace` is a small function that runs a simulation with a given seed and
turns its whole trace into a string; two traces are equal only if every
record is equal. The test runs seed 5 twice and expects the same trace, and
seeds 5 and 6 and expects different ones.

An algorithm can break determinism without noticing, for instance by
ranging over a Go map to decide what to send: Go visits a map in a
different order on every run. This test would catch it.

## Run them

```bash
go test ./examples/tutorial/lesson03 -v
```

The flag `-v` prints every test, not only the failing ones:

```
--- PASS: TestEveryNodeDeliversOnce (0.04s)
--- PASS: TestOracleAgreesWithOutputs (0.00s)
--- PASS: TestMessagesPerLink (0.00s)
--- PASS: TestDeterminism (0.00s)
--- PASS: TestSlowLink (0.00s)
PASS
```

They all pass under the assumptions: no message lost, no node crashing.

## What tests do not tell you

Tests are useful to find errors. When they pass, they mean: *in the runs we
tried, nothing went wrong*. Three observations follow:

- **They are not a proof.** Testing can show the presence of bugs, never
  their absence. That flooding is correct on every connected network is
  proved on paper (by induction on the distance from the initiator), or by
  model checking a model of it, not by running it on some tests.
- **The runs are not a statistical sample.** The seeds explore the orders
  of messages unevenly, and topologies and sizes were chosen by hand. Even
  450 passing runs support no claim like "it fails with probability below
  1%": such a claim would be about the delay distribution we picked, not
  about the algorithm, and for flooding under its assumptions the
  probability of failing is exactly 0.
- **Quantitative questions belong to experiments.** "How often does
  flooding fail when nodes crash?" is a statistical question, about a
  well-defined random model of faults, answered with independent
  replications and confidence intervals. That is what experiment campaigns
  do (lessons 11–13).

In the next lessons we weaken our assumptions, starting from this question:
what happens when a node crashes?

## Exercises

1. Break the algorithm on purpose: forward the message also to the sender
   (`n.Broadcast(msg)`). Which test fails? Do validity and no duplication
   still hold?
2. Remove the `received.Get(n)` check, and bound the run with `MaxTime:
   30` in `config` (without a bound it would never end: lesson 7 explains
   why). How many times does each node deliver, and what does
   `sim.Violations()` say?
3. Write a test for the time it takes: on a line of n nodes with `Delay:
   &core.FixedDelay{Min: 1, Max: 1}`, the last node delivers at t = n − 1.
4. Write a targeted test of your own: on a full mesh of five nodes, make
   every link from the initiator slow except one. Through which node does
   the value reach the others, and when?

Next: [4. When a node crashes](04-when-a-node-crashes.md).
