# 11. A campaign

Tests and traces tell whether an algorithm is right. Some questions are of
another kind:

- *how often* does flooding fail when some nodes lie?
- *how many* messages does reliable flooding cost when nodes crash?
- *up to how many* liars does Bracha still work?

These are quantitative questions. Their answer is not "yes" or "no" but a
number, and the number depends on random choices — delays, which nodes
fail, when. A single run cannot answer them, and a few tests cannot either:
you need many independent runs, and a statistic computed over them. An
**experiment campaign** organises exactly this. In this lesson you learn
what a campaign is, and you write one that measures the three algorithms of
the tutorial — naive flooding, reliable flooding and Bracha — under crashes
and under liars.

The code is in
[`examples/tutorial/lesson11/`](../../examples/tutorial/lesson11).

## The idea of a campaign

A campaign answers a question by running the simulator many times, in a
planned way. Its ingredients are five:

1. **Parameters**: the things that vary, because the question is about
   them. In "how does flooding behave as the number of liars grows?", the
   number of liars is a parameter. Each parameter has a list of **values**
   to try: for the number of liars, 0, 1, 2, 3.
2. **Scenarios**: a scenario is a choice of one value for each parameter —
   for instance "naive flooding, 2 liars". The campaign tries every
   combination of the values: with two parameters of 3 and 4 values, 12
   scenarios.
3. **Replications**: each scenario is run many times, each time with
   different random choices (delays, crash times). One run of a scenario
   can be lucky or unlucky; many runs show what happens *typically*, and
   how often.
4. **Measures**: what is observed on every run, to answer the question.
   "Did every correct node deliver the right value?" is a measure whose
   answer, on each run, is yes or no. "How many messages were sent?" is a
   measure whose answer is a number.
5. **Statistics**: for each scenario, the observations of its runs are
   summarised: the fraction of runs where the answer was yes, the average
   number of messages.

The result is a table with one row per scenario and one column per
measure. Reading it — and reading it right — is the subject of the next
lesson.

## Our campaign

The question: *how do the three algorithms of the tutorial behave as the
number of faulty nodes grows, when the faulty nodes crash and when they
lie?*

The parameters and their values:

| Parameter | Meaning | Values |
|---|---|---|
| `algorithm` | the broadcast algorithm | naive flooding, reliable flooding, Bracha |
| `failure` | what the faulty nodes do | crash (permanently, at t=1), liar (lesson 8) |
| `n` | the number of nodes of the network | 10 |
| `f` | the number of faulty nodes | 0, 1, 2, 3, 4, 5 |

The parameter `n` has a single value here: the network always has 10 nodes,
in a full mesh, as Bracha requires. It is a parameter all the same, so that
the algorithms can read it (Bracha needs n to compute F) and so that you can
add sizes later. The faulty nodes are the last f nodes, N9, N8, …, and never
N0, the initiator.

This makes 3 × 2 × 1 × 6 = 36 scenarios. Each is run 100 times: 3600 runs.

The measures:

| Measure | Question it answers, on one run | Kind |
|---|---|---|
| `validity` | did every correct node deliver the initiator's value? | yes/no |
| `agreement` | did all the correct nodes that delivered deliver the same value? | yes/no |
| `latency_95` | by what time had 95% of the correct nodes delivered? | a time, which some runs never reach |
| `messages` | how many messages were sent? | a number |
| `terminated` | did the run end by itself, before the horizon (lesson 7)? | yes/no |

The three algorithms are the ones you wrote, in their reference versions in
[`examples/broadcast/`](../../examples/broadcast): `naiveflood`, `ackflood`
(the reliable flooding of lessons 5–6) and `bracha`. A campaign imports
them as packages.

## Declaring it in DIASIM

A campaign is a value of type `experiment.Campaign`, from package
`diasim/pkg/experiment`. Its fields are the ingredients above:

```go
experiment.Campaign{
	Name: "lesson11",
	Seed: 1,
	Parameters: []experiment.Parameter{
		algorithm,
		failure,
		experiment.Ints("n", 10),
		experiment.Range("f", 0, 5),
	},
	Network:   experiment.Network{Size: "n"},
	Algorithm: algorithm,
	Faults:    failure,
	Sim: experiment.Sim{
		Delay:   func() core.DelayModel { return &core.SeededDelay{Min: 1, Max: 10} },
		MaxTime: 300,
	},
	Measures: []experiment.Measure{
		metrics.Validity("hello"),
		metrics.AgreementOf(),
		metrics.Latency(0.95),
		experiment.Messages(),
		experiment.Terminated(),
	},
	Replications: experiment.Replications{Min: 100},
}
```

We go through it field by field.

### `Seed`

The seed of the campaign: every random choice of every run derives from it
and from the number of the replication. The same campaign with the same seed
gives the same results.

### `Parameters`

The four parameters. Two of them have numbers as values:

- `experiment.Ints("n", 10)` declares the parameter `n` with the given
  values, here the single value 10;
- `experiment.Range("f", 0, 5)` declares the parameter `f` with the values
  0, 1, …, 5.

The other two, `algorithm` and `failure`, have *pieces of a run* as values:
an algorithm, and a set of faults. They are declared as variables, because
they are used twice in the campaign (see `Algorithm` and `Faults` below):

```go
var algorithm = experiment.Algorithms("algorithm",
	experiment.Option("naive", func(s experiment.Scenario) core.Algorithm {
		return &naiveflood.Algorithm{Initiator: "N0", Value: "hello"}
	}),
	experiment.Option("reliable", func(s experiment.Scenario) core.Algorithm {
		return &ackflood.Algorithm{Initiator: "N0", Value: "hello"}
	}),
	experiment.Option("bracha", func(s experiment.Scenario) core.Algorithm {
		return &bracha.Algorithm{Broadcaster: "N0", Value: "hello", F: (s.Int("n") - 1) / 3}
	}),
)
```

- `experiment.Algorithms("algorithm", ...)` declares a parameter named
  `algorithm` whose values are algorithms.
- Each value is an `experiment.Option`: a name (`"naive"`), and a function
  that builds the algorithm.
- The function receives the scenario of the run, as a value `s` of type
  `experiment.Scenario`, and can read the values of the other parameters
  from it: `s.Int("n")` is the number of nodes.
  Bracha uses it to tolerate the largest possible F, (n − 1)/3 = 3.
- The value is a function and not an algorithm because the runs
  execute in parallel, on all the cores: each run calls the function and
  gets its own algorithm.

```go
var failure = experiment.Faultloads("failure",
	experiment.Option("crash", func(s experiment.Scenario, net faults.Net) faults.Faultload {
		return faults.Crash(net.Last(s.Int("f")), 1)
	}),
	experiment.Option("liar", func(s experiment.Scenario, net faults.Net) faults.Faultload {
		return faults.Byzantine(net.Last(s.Int("f")), adversary.Intercept(liar{Value: "evil"}))
	}),
)
```

- `experiment.Faultloads("failure", ...)` declares a parameter named
  `failure` whose values are **faultloads**: the faults of a run, built with
  package `diasim/pkg/faults`.
- Each function receives the scenario `s` and `net`, the nodes of the run.
  `s.Int("f")` is the number of faulty nodes, and `net.Last(k)` the last k
  nodes.
- `faults.Crash(nodes, 1)` crashes the given nodes permanently at t=1.
- `faults.Byzantine(nodes, adv)` makes them Byzantine, controlled by the
  adversary `adv`: here the liar of lesson 8, written for the messages of
  the three algorithms (see `main.go`).

### `Network`, `Algorithm`, `Faults`, `Sim`

These fields say how each run is built:

- `Network: experiment.Network{Size: "n"}` gives the nodes and the
  topology: as many nodes as the value of the parameter `n`, in a full mesh
  (the default topology).
- `Algorithm: algorithm` and `Faults: failure` say where the algorithm and
  the faults of each run come from: from the values of those two
  parameters.
- `Sim` holds the settings of the simulator: the delay model — a function
  again, since a delay model has state — and the horizon. **A campaign must
  have a horizon**: among thousands of runs, some may never end (lesson 7),
  and `Run` refuses a campaign without one.

### `Measures`

Package `diasim/pkg/metrics` has the standard measures of broadcast,
computed from `outputs.Deliver` on the correct nodes: `metrics.Validity`,
`metrics.AgreementOf` and `metrics.Latency`. Package `experiment` has the
measures about the run itself: `experiment.Messages` and
`experiment.Terminated`.

### `Replications`

`Min: 100` runs each scenario 100 times. Replication r of every scenario
uses the seed of the campaign and the number r, so the replications of a
scenario are independent of each other.

## Running it

```go
c := campaign()
res, err := c.Run(experiment.Options{Out: "results/lesson11", Progress: os.Stderr})
if err != nil {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
res.Print(os.Stdout)
```

```bash
go run ./examples/tutorial/lesson11
```

`c.Run` builds the 36 scenarios, runs the 3600 runs on all the cores, and
computes the statistics; `Progress` receives a line as the runs go. The
whole campaign takes about a second. With `Out`, it writes four files in
`results/lesson11/`:

| File | Content |
|---|---|
| `runs.jsonl` | one line per run: its scenario, replication, seed, and what every measure observed |
| `summary.csv` | one row per scenario, with every statistic, for a spreadsheet or a plotting tool |
| `summary.md` | the table that `res.Print` shows |
| `campaign.json` | the declaration: parameters, measures, replications, the version of the code |

## A first look at the results

`res.Print` shows one row per scenario. Here are a few of them:

```
| algorithm | failure | n | f | runs | validity | agreement | latency_95 | messages | terminated |
|---|---|---|---|---|---|---|---|---|---|
| naive | crash | 10 | 3 | 100 | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] | median 6 (100/100) | 57 ± 0 | 1.00 [0.96, 1.00] |
| naive | liar | 10 | 1 | 100 | 0.66 [0.56, 0.75] | 0.66 [0.56, 0.75] | median 6 (100/100) | 81 ± 0 | 1.00 [0.96, 1.00] |
| reliable | crash | 10 | 0 | 100 | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] | median 6 (100/100) | 532.9 ± 3.5 | 1.00 [0.96, 1.00] |
| reliable | crash | 10 | 1 | 100 | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] | median 6 (100/100) | 978.1 ± 3.2 | 0.00 [0.00, 0.04] |
| bracha | liar | 10 | 3 | 100 | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] | median 28 (100/100) | 189 ± 0 | 1.00 [0.96, 1.00] |
```

The first columns are the scenario; `runs` is the number of runs of the
scenario; then one column per measure. Each kind of measure is summarised
in its own way:

- a **yes/no** measure shows the fraction of runs where the answer was yes:
  `0.66` means that in 66 runs out of 100 every correct node delivered
  `hello`. The two numbers in brackets say how precise this fraction is;
  they are the subject of the next lesson.
- a **number** shows the average over the runs: `532.9` messages; `± 3.5`
  again says how precise it is.
- a **time** shows the median over the runs, and in how many runs the event
  happened at all: `median 28 (100/100)`. When it happened in no run, the
  cell says `censored (0/100)`.

Already at a glance the table answers our question:

- **Crashes on a full mesh do not hurt flooding.** The initiator sends the
  value directly to every node, so a crashed node matters to nobody: naive
  flooding has validity 1 for every f.
- **Liars do.** With one liar out of ten nodes, naive flooding fools some
  correct node in a third of the runs (validity 0.66), and the more liars,
  the worse. Reliable flooding is no better: retransmissions protect
  against losses, not against lies.
- **Reliable flooding is expensive here**: 533 messages without faults,
  against 81 for naive flooding. `ackflood` retransmits every 5 time units,
  but with delays up to 10 an acknowledgement can take 20: many
  retransmissions are not needed (lesson 5, "How long to wait"). With a
  permanent crash it never ends by itself (`terminated` 0, lesson 7): it
  retransmits to the crashed nodes until the horizon.
- **Bracha holds up to f = 3**, its F, under both crashes and liars, at the
  price of three rounds of messages (latency 20–28 instead of 6). From
  f = 4 on its validity is 0 — while its agreement stays at 1.00. The next
  lesson explains why that 1.00 is not good news.

## Reopening a run

A campaign tells you that some runs went wrong; to see why, you reopen one.
The last part of `main` finds the first run of naive flooding with one liar
where validity failed, and runs it again with `c.One`:

```go
sim := c.One(r.Scenario, r.Replica)
```

`c.One(scenario, replication)` executes that replication of that
scenario again, exactly, and returns the simulator with its full trace:
everything of lessons 2 and 10 applies.

```
naive, liar, f=1, replica 4: map[N0:hello N1:hello N2:evil N3:hello N4:hello N5:hello N6:evil N7:hello N8:hello N9:hello]
```

N9 is the liar (its own output means nothing, lesson 8); N2 and N6 received
its `evil` before the initiator's `hello`.

## Tests

`main_test.go` runs the campaign with 20 replications per scenario instead
of 100, and checks the facts above: naive flooding has validity 1 under
every number of crashes, and less than 1 with one liar; reliable flooding
never terminates with a permanent crash; Bracha has validity 1 with up to
three liars.

## Exercises

1. Add n = 13 to the parameter n (`experiment.Ints("n", 10, 13)`). Up to which
   f does Bracha hold now?
2. Add a third failure, `"silent"`, with `adversary.Silent{}`. How do the
   three algorithms behave, and how does it compare with `"crash"`?
3. Remove the option `"bracha"`, and replace the full mesh with a ring
   (`Network: experiment.Network{Size: "n", Topology: experiment.Ring}`).
   Which measures change under crashes, and why? Why can Bracha not run on
   a ring?
4. Look at `runs.jsonl` for the scenario (reliable, crash, f=1). What is
   `end_reason` for each run?

Next: [12. Reading the results](12-reading-the-results.md) — how precise
the numbers are, how many faults an algorithm tolerates, and a trap.
