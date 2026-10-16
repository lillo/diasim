# DIASIM tutorial

This tutorial shows you how to use DIASIM to implement a distributed
algorithm and to experiment with it under different circumstances. You
start by implementing a simple broadcast algorithm, flooding, and running it
on a network without crashes or adversaries; then you add crashes, and make
the algorithm reliable with acknowledgements and timers; then you add a
Byzantine node and meet Bracha's algorithm; finally, you compare these three
algorithms in an experiment campaign, learn to read the results, and
compare two versions of an algorithm.

Every lesson comes with its code, in `examples/tutorial/lessonNN/`. You can
run the code and its tests with:

```bash
go run ./examples/tutorial/lessonNN
go test ./examples/tutorial/lessonNN
```

As a suggestion, write your own version of the code as you read, and
compare it with ours when you are stuck.

| Lesson | You will | You will learn |
|---|---|---|
| [1. A first algorithm](01-first-algorithm.md) | write naive flooding and run it on a ring | defining handlers, sending messages, state variables, outputs, running a simulation |
| [2. Reading a trace](02-reading-a-trace.md) | follow the value from node to node | the trace, notes, `cmd/trace`, determinism |
| [3. Testing an algorithm](03-testing-an-algorithm.md) | check that every node delivers once | tests on the outputs, oracles, random and targeted runs, what tests do not tell you |
| [4. When a node crashes](04-when-a-node-crashes.md) | lose the value with one crash at the wrong time | crashes and recoveries, losses, the specification under failures |
| [5. Acknowledgements and timers](05-acknowledgements-and-timers.md) | make flooding reliable | type switches, timers, acknowledgements and retransmission |
| [6. Delivering twice](06-delivering-twice.md) | find why a restarted node delivers again | clean restart, stable variables, what to keep |
| [7. Never stopping](07-never-stopping.md) | bound a run that never ends | the horizon, stop conditions, and one that stops too early |
| [8. A Byzantine node](08-a-byzantine-node.md) | watch a node lie | Byzantine nodes, interceptors, integrity and consistency, the threat model |
| [9. Bracha](09-bracha.md) | tolerate F liars out of n > 3F | quorums and their thresholds, coalitions |
| [10. Replaying a run](10-replaying-a-run.md) | reopen a run that went wrong | why the seed is not enough, replay, divergences |
| [11. A campaign](11-a-campaign.md) | measure the three algorithms under crashes and liars | parameters, scenarios, replications, measures, package experiment |
| [12. How sure are we?](12-how-sure-are-we.md) | run one scenario 10, 100 and 1000 times | estimates, confidence intervals, sequential stopping, Monte Carlo and rare events |
| [13. How many faults does it tolerate?](13-how-many-faults.md) | find the threshold of each algorithm, and Bracha's F | thresholds, levels, the gap from the theory, analysing runs with pydiasim |
| [14. A number that lies](14-a-number-that-lies.md) | see Bracha agree beyond F, on nothing and on a lie | vacuous properties, safety and liveness |
| [15. Comparing variants](15-comparing-variants.md) | compare two retransmission intervals on the same runs | common random numbers, paired comparisons, p-values |

You need Go 1.22 or newer and a copy of the repository. Lessons 13 to 15
also need Python 3.10 or newer, to analyse the runs of a campaign with
pydiasim (lesson 13 shows how to install it).

```bash
git clone https://github.com/lillo/diasim.git
cd diasim
go run ./examples/tutorial/lesson01
```

The reference documentation is the package documentation: `go doc
github.com/lillo/diasim/pkg/core` explains the execution model, `go doc -all
github.com/lillo/diasim/pkg/core` every type and function. The algorithms you build here are
in [`examples/`](../../examples), with the others DIASIM includes.
