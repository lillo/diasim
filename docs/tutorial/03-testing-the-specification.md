# 3. Testing the specification

In lesson 2 you followed one run of flooding in its trace. But one run is
only one of the possible executions of the algorithm. The execution is
asynchronous: with other delays, the messages arrive in another order, and
the algorithm takes other paths. A run with seed 1 tells you that flooding
worked *with the delays of seed 1*; it says nothing about seed 2.

To say that an algorithm is correct, we first need to say precisely what it
must do: its **specification**. A specification is a list of properties of
the observable behaviour of the algorithm — what it outputs — that must hold
in *every* execution, under stated assumptions about the network. Then we
check those properties.

We cannot run every execution, but we can run many — with different seeds,
sizes and topologies — and let the computer check the properties on each of
them. In Go, the natural tool for this is a **test**: a function that runs
some code and reports an error if a property does not hold. In this lesson
you write the specification of flooding and the tests that check it on
hundreds of runs.

The code is in [`tutorial/lesson03/`](../../tutorial/lesson03): `main.go` is
the flooding of lesson 2 with two additions (a `config` function and an
oracle), and `main_test.go` contains the tests.

## The specification of flooding

**Assumptions**: the network is connected, no message is lost, no node
crashes, no node misbehaves.

**Properties**, stated on the `Deliver` output:

- **validity**: every node delivers the initiator's value;
- **no duplication**: every node delivers at most once.

Together: every node delivers the initiator's value exactly once.

**Cost**: each node sends the value once to each neighbour except the one it
got it from, while the initiator sends it to all its neighbours. With n
nodes and m links, flooding sends exactly 2m − (n − 1) messages (lesson 1).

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
`tutorial/lesson03/main_test.go`, in the same package as the algorithm, so
they can use its types, variables and functions.

## Preparing the runs

To run many simulations, the tests need to build them easily. `main.go`
gathers the configuration of lessons 1 and 2 in a function, with the
topology and the seed as parameters:

```go
func config(ids []core.NodeID, topo core.TopologyReader, seed int64) core.SimConfig {
	return core.SimConfig{
		Nodes:     ids,
		Topology:  topo,
		Algorithm: &Flood{Initiator: ids[0], Value: "hello"},
		Delay:     &core.SeededDelay{Min: 1, Max: 5},
		Seed:      seed,
		LogOutput: io.Discard, // no trace: hundreds of runs
	}
}
```

The initiator is the first node, `ids[0]`. The trace is off: a test runs
hundreds of simulations, and their traces are not needed unless one fails.

The test file lists the topologies to try, each with a name to print in
error messages:

```go
var networks = []network{
	{"ring", topology.Ring},
	{"line", topology.Line},
	{"mesh", topology.FullMesh},
}
```

Each entry holds a function that builds the topology from the list of
nodes, so the same entry serves any number of nodes.

## Checking validity and no duplication

The first test checks the two properties on 450 runs: 3 topologies, 3 sizes,
50 seeds.

```go
func TestEveryNodeDeliversOnce(t *testing.T) {
	for _, net := range networks {                     // 3 topologies
		for _, size := range []int{2, 5, 12} {         // 3 sizes
			for seed := int64(1); seed <= 50; seed++ { // 50 seeds
				ids := core.IDs("N", size)
				sim := core.New(config(ids, net.build(ids), seed))
				sim.Run()
				for _, id := range ids {
					got := outputs.Deliver.Values(sim, id)
					if len(got) != 1 || got[0] != "hello" {
						t.Fatalf("%s, %d nodes, seed %d: %s delivered %v", net.name, size, seed, id, got)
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
   Each combination is one run.
2. `core.IDs("N", size)` creates the nodes, `net.build(ids)` the topology,
   and `config(...)` the configuration; `core.New` creates the simulator and
   `sim.Run()` runs it.
3. For every node, `outputs.Deliver.Values(sim, id)` returns the list of
   values the node delivered, in order. The specification asks for exactly
   one value, the initiator's: the list must have length 1 and contain
   `"hello"`. If it does not, `t.Fatalf` stops the test with a message that
   says which run and which node failed.
4. `sim.Violations()` lists the breaches of the semantics of the outputs
   that the simulator detected. `Deliver` is a *once* output, so a second
   delivery would appear here as a violation. The list must be empty.

The test reads the **outputs**, not the algorithm's variables: the
specification speaks of deliveries, and deliveries are an output. Whatever
the algorithm keeps inside, what it promises is what it outputs.

Why 50 seeds? Each seed draws different delays, and so a different order in
which messages arrive: a test on one seed checks one interleaving, a test on
fifty checks fifty. And when a test fails, its message names the seed: that
run can be repeated exactly, with its trace on (lesson 2), to see what went
wrong.

## Oracles

Sometimes a test needs to look inside a node, at state that is not an
output. An **oracle** is a function that reads a node's variables after the
run. `main.go` defines one:

```go
func Received(sim *core.Simulator, id core.NodeID) bool {
	return received.Get(sim.Inspect(id))
}
```

`sim.Inspect(id)` gives a read-only view of node `id`, and
`received.Get(...)` reads the variable on that view, exactly as the
algorithm reads it on the node. Since the oracle uses the same variable as
the algorithm, `received`, it cannot read the wrong one.

The second test checks that the oracle and the outputs tell the same story:
a node has received the value exactly when it delivered it once.

```go
func TestOracleAgreesWithOutputs(t *testing.T) {
	ids := core.IDs("N", 6)
	sim := core.New(config(ids, topology.Ring(ids), 7))
	sim.Run()
	for _, id := range ids {
		if Received(sim, id) != (len(outputs.Deliver.Values(sim, id)) == 1) {
			t.Errorf("%s: oracle %v, outputs %v", id, Received(sim, id), outputs.Deliver.Values(sim, id))
		}
	}
}
```

Oracles are handy for internal state; for what the algorithm promises,
prefer the outputs.

## Checking the cost

The third test checks the number of messages. The trace kept in memory
(lesson 2) has a `MSG_SEND` record for every message sent, so counting them
gives the cost of the run:

```go
func TestMessagesPerLink(t *testing.T) {
	for _, net := range networks {
		ids := core.IDs("N", 12)
		topo := net.build(ids)
		links := 0
		for _, id := range ids {
			links += len(topo.Neighbors(id))
		}
		sim := core.New(config(ids, topo, 3))
		sim.Run()
		sent := 0
		for _, r := range sim.Logger().Records() {
			if r.Kind == core.KindMsgSend {
				sent++
			}
		}
		if want := links - (len(ids) - 1); sent != want {
			t.Errorf("%s: %d messages, want %d (%d directed links)", net.name, sent, want, links)
		}
	}
}
```

- `topo.Neighbors(id)` returns the neighbours of a node. Summing their
  number over all nodes counts every link twice, once from each end: the
  result, `links`, is 2m.
- `sim.Logger().Records()` returns the records of the trace; `r.Kind` is the
  kind of a record, and `core.KindMsgSend` the kind of a send.
- The expected count is 2m − (n − 1): `links - (len(ids) - 1)`.

## Checking determinism

Lesson 2 claimed that the same seed always gives the same run. That is a
property too, and it can be tested:

```go
func TestDeterminism(t *testing.T) {
	ids := core.IDs("N", 8)
	trace := func(seed int64) string {
		sim := core.New(config(ids, topology.Ring(ids), seed))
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
go test ./tutorial/lesson03 -v
```

The flag `-v` prints every test, not only the failing ones:

```
--- PASS: TestEveryNodeDeliversOnce (0.04s)
--- PASS: TestOracleAgreesWithOutputs (0.00s)
--- PASS: TestMessagesPerLink (0.00s)
--- PASS: TestDeterminism (0.00s)
PASS
```

All four pass — under the assumptions of the specification: no message
lost, no node crashing. The next lesson takes those assumptions away.

## Exercises

1. Break the algorithm on purpose: forward the message also to the sender
   (`n.Broadcast(msg)`). Which test fails? Does the specification still
   hold?
2. Remove the `received.Get(n)` check, and bound the run with `MaxTime:
   30` in `config` (without a bound it would never end: lesson 7 explains
   why). How many times does each node deliver, and what does
   `sim.Violations()` say?
3. Write a test for the time it takes: on a line of n nodes with `Delay:
   &core.FixedDelay{Min: 1, Max: 1}`, the last node delivers at t = n − 1.

Next: 4. When a node crashes.
