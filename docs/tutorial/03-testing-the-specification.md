# 3. Testing the specification

Looking at a trace tells you what happened in one run. To trust an algorithm
you need to check what it promises — its **specification** — on many runs:
other delays, other sizes, other topologies. In this lesson you write that
check as Go tests.

The code is in [`tutorial/lesson03/`](../../tutorial/lesson03): `main.go` is the
flooding of lesson 2 with a `config` function and an oracle, `main_test.go`
the tests.

## What flooding promises

On a reliable, connected network — no message lost, no node failing:

- **validity**: every node delivers the initiator's value;
- **no duplication**: every node delivers it once.

And its cost: each node sends the value once to each neighbour except the
one it got it from (the initiator to all), so with n nodes and L directed
links flooding sends exactly L − (n − 1) messages.

## Tests on the outputs

The specification speaks of deliveries, and deliveries are an output: the
test reads `outputs.Deliver`, not the algorithm's variables. Whatever the
algorithm keeps inside, what it promises is what it outputs.

```go
func TestEveryNodeDeliversOnce(t *testing.T) {
	for name, build := range networks() {          // ring, line, full mesh
		for _, size := range []int{2, 5, 12} {
			for seed := int64(1); seed <= 50; seed++ { // 50 different runs
				ids := core.IDs("N", size)
				sim := core.New(config(ids, build(ids), seed))
				sim.Run()
				for _, id := range ids {
					got := outputs.Deliver.Values(sim, id)
					if len(got) != 1 || got[0] != "hello" {
						t.Fatalf("%s, %d nodes, seed %d: %s delivered %v", name, size, seed, id, got)
					}
				}
				if v := sim.Violations(); len(v) > 0 {
					t.Fatalf("%s, %d nodes, seed %d: %v", name, size, seed, v)
				}
			}
		}
	}
}
```

`config` builds the simulation of the previous lessons for a given topology
and seed, with the trace off: 450 runs take a few milliseconds.

Varying the seed varies the delays, and so the order in which messages
arrive. A test on one seed checks one interleaving; a test on fifty checks
fifty. When a test fails, its message names the seed: the run can be
repeated exactly, with its trace on (lesson 2).

`sim.Violations()` lists the breaches of output semantics: a second
delivery of a *once* output would be there.

## Oracles

Sometimes a test needs to look inside a node. An **oracle** is a function
that reads a node's variables after the run, through `sim.Inspect`:

```go
func Received(sim *core.Simulator, id core.NodeID) bool {
	return received.Get(sim.Inspect(id))
}
```

It uses the same variable the algorithm uses — `received` — so it cannot
read the wrong one. Oracles are handy for state that is not an output; for
what the algorithm promises, prefer the outputs.

## Counting messages

The trace counts too. Each `MSG_SEND` record is a message sent:

```go
sent := 0
for _, r := range sim.Logger().Records() {
	if r.Kind == core.KindMsgSend {
		sent++
	}
}
if want := links - (len(ids) - 1); sent != want {
	t.Errorf("%s: %d messages, want %d (%d directed links)", name, sent, want, links)
}
```

## Determinism as a test

That the same seed gives the same run is itself testable:

```go
if trace(5) != trace(5) {
	t.Error("two runs with seed 5 differ")
}
```

A handler that broke determinism — for instance by ranging over a Go map to
decide what to send, whose order changes from run to run — would fail it.

## Run them

```bash
go test ./tutorial/lesson03 -v
```

```
--- PASS: TestEveryNodeDeliversOnce (0.04s)
--- PASS: TestOracleAgreesWithOutputs (0.00s)
--- PASS: TestMessagesPerLink (0.00s)
--- PASS: TestDeterminism (0.00s)
PASS
```

They pass — on a reliable network. The next lesson takes that assumption
away.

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
