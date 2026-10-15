Devi spiegare meglio: prima l'idea e poi vai sull'esempio altrimenti non si capisce nulla.

Il termine Point è un po' misleading.

# 11. A campaign

Lessons 1–10 asked whether an algorithm is right, and answered with tests
and traces. Some questions are of another kind: *how often* does flooding
fail when f nodes lie? *How many* messages does reliable flooding cost when
nodes crash? *Up to how many* liars does Bracha hold? Single tests cannot answer them: they are statistical questions, about a
well-defined random model of faults, and they need many independent runs
and a statistic for each answer. This is what an **experiment campaign**
does.

In this lesson you write a campaign that measures the three algorithms of
the tutorial — naive flooding, reliable flooding and Bracha — under crashes
and under liars, as the number f of faulty nodes grows. 

The code is in
[`examples/tutorial/lesson11/`](../../examples/tutorial/lesson11). It uses
the reference versions of the three algorithms, in
[`examples/broadcast/`](../../examples/broadcast): `naiveflood`, `ackflood`
(the reliable flooding of lessons 5–6, with `HELLO`) and `bracha`. They are
the algorithms you wrote, as packages that a campaign can import.

## What a campaign is

A campaign is declared by specifying what varies, how a run is
built, and what is measured. 

Introduci bene i punti sotto. cosa sono?

- **Factors** are what varies: here the algorithm, the kind of failure, the
  number of nodes n and the number of faulty nodes f. Each factor has
  *levels*: the algorithm has three, f has six (0 to 5).
- A **point** is a combination of levels, one for each factor: (bracha,
  liar, n=10, f=4). Every combination is a point: 3 × 2 × 1 × 6 = 36 points.
- Each point is run many times, with different random choices: the
  **replications**. Here 100 per point, 3600 runs in all.
- **Measures** are observed on every run — did every correct node deliver
  the value? how many messages were sent? — and aggregated over the
  replications of a point with the statistic that suits each.

## The declaration

The campaign is a value of type `experiment.Campaign`:

```go
experiment.Campaign{
	Name: "lesson11",
	Seed: 1,
	Factors: []experiment.Factor{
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

We explain the campaign field by field:

**`Seed`** is the seed of the campaign: every random choice of every run
derives from it and from the replication number. The same campaign with the
same seed gives the same results.

**`Factors`.** richiama anche gli altri factors
`experiment.Ints("n", 10)` is a factor with the given integer
levels — a single one here, n = 10; 

cosa rappresenta n? la dimensione della rete? come varia?

`experiment.Range("f", 0, 5)` has the

cosa rappresenta f?

levels 0, 1, …, 5. The first two factors are special, because their levels
are not numbers but pieces of the run:

```go
var algorithm = experiment.Algorithms("algorithm",
	experiment.Option("naive", func(p experiment.Point) core.Algorithm {
		return &naiveflood.Algorithm{Initiator: "N0", Value: "hello"}
	}),
	experiment.Option("reliable", func(p experiment.Point) core.Algorithm {
		return &ackflood.Algorithm{Initiator: "N0", Value: "hello"}
	}),
	experiment.Option("bracha", func(p experiment.Point) core.Algorithm {
		return &bracha.Algorithm{Broadcaster: "N0", Value: "hello", F: (p.Int("n") - 1) / 3}
	}),
)
```

vanno spiegate meglio le variabili della capagna come si definisco e come si usano.

`experiment.Algorithms` declares a factor whose levels are algorithms. Each
level is an `experiment.Option`: a name, and a function that builds the
algorithm for a point. The point `p` gives the levels of the other factors:
`p.Int("n")` is the number of nodes, so Bracha is configured for the largest
F it can tolerate, (n − 1)/3 = 3. The option is a function, not a value,
because the runs execute in parallel on all the cores, and each run needs
its own algorithm value.



```go
var failure = experiment.Faultloads("failure",
	experiment.Option("crash", func(p experiment.Point, net faults.Net) faults.Faultload {
		return faults.Crash(net.Last(p.Int("f")), 1)
	}),
	experiment.Option("liar", func(p experiment.Point, net faults.Net) faults.Faultload {
		return faults.Byzantine(net.Last(p.Int("f")), adversary.Intercept(liar{Value: "evil"}))
	}),
)
```

`experiment.Faultloads` declares a factor whose levels are *faultloads*:
the faults of a run, from package `diasim/pkg/faults`. `faults.Crash(nodes,
1)` crashes the nodes permanently at t=1; `faults.Byzantine(nodes, adv)`
makes them Byzantine, run by `adv`. `net` names the nodes of the run without
writing identifiers: `net.Last(k)` is the last k nodes, so the faulty nodes
are N9, N8, … and never N0, the initiator. `liar` is the liar of lesson 8,
written for the messages of the three algorithms.

The factor `algorithm` appears twice in the declaration: in `Factors`, as a
factor of the design, and in `Algorithm`, as the source of the algorithm of
each run. The same for `failure` and `Faults`.

**`Network`** gives the nodes and the topology: `Size: "n"` says that the
number of nodes is the factor n; the topology is a full mesh by default
(Bracha needs one).

**`Sim`** holds the settings of the simulator for every run: the delay model
— a constructor, again, since a delay model has state — and the horizon.
**A campaign must have a horizon**: `Run` refuses one without it, since among
thousands of runs some may never end (lesson 7).

**`Measures`.** Package `diasim/pkg/metrics` has the standard measures of
broadcast, computed from `outputs.Deliver` on the correct nodes:

- `metrics.Validity("hello")`: every correct node delivered `hello` — a
  *proportion*: each run says yes or no;
- `metrics.AgreementOf()`: no two correct nodes delivered different values
  (consistency, lesson 8);
- `metrics.Latency(0.95)`: the time by which 95% of the correct nodes have
  delivered — a *time*, which some runs never reach;
- `experiment.Messages()`: the messages sent — a *count*;
- `experiment.Terminated()`: the run ended by itself, not at the horizon.

**`Replications`**: `Min: 100` runs every point 100 times. Replication r of
every point uses the campaign's seed and replication r: two points with the
same r see the same random choices, which lesson 13 will use.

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

`Run` builds the 36 points, runs the 3600 runs on all the cores, and
aggregates the measures; `Progress` receives a line as the runs go. The
whole campaign takes about a second. With `Out`, it writes four files in
`results/lesson11/`:

| File | Content |
|---|---|
| `runs.jsonl` | one line per run: its point, replica, seed, and the observation of every measure |
| `summary.csv` | one row per point, every aggregate, for a spreadsheet or a plotting tool |
| `summary.md` | the table that `Print` shows, and the findings of the analyses (lesson 12) |
| `campaign.json` | the declaration: factors, measures, replications, the version of the code |

```bash
go run ./examples/tutorial/lesson11
```

## A first look at the results

`Print` shows one row per point (here a few of them):

```
| algorithm | failure | n | f | runs | validity | agreement | latency_95 | messages | terminated |
|---|---|---|---|---|---|---|---|---|---|
| naive | crash | 10 | 3 | 100 | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] | median 6 (100/100) | 57 ± 0 | 1.00 [0.96, 1.00] |
| naive | liar | 10 | 1 | 100 | 0.66 [0.56, 0.75] | 0.66 [0.56, 0.75] | median 6 (100/100) | 81 ± 0 | 1.00 [0.96, 1.00] |
| reliable | crash | 10 | 0 | 100 | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] | median 6 (100/100) | 532.9 ± 3.5 | 1.00 [0.96, 1.00] |
| reliable | crash | 10 | 1 | 100 | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] | median 6 (100/100) | 978.1 ± 3.2 | 0.00 [0.00, 0.04] |
| bracha | liar | 10 | 3 | 100 | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] | median 28 (100/100) | 189 ± 0 | 1.00 [0.96, 1.00] |
```

Each kind of measure has its own statistic:

- a **proportion** shows the fraction of runs where it held, and its 95%
  confidence interval in brackets: `0.66 [0.56, 0.75]` means that in 66 runs
  out of 100 every correct node delivered `hello`, and that the true
  probability is between 0.56 and 0.75 with 95% confidence;
- a **count** shows the mean, with the half-width of its interval: `532.9 ±
  3.5`;
- a **time** shows the median over the runs, and in how many runs the event
  happened: `median 28 (100/100)`. When it happened in no run, the cell says
  `censored (0/100)`.

What lesson 12 explains in detail, the table already shows at a glance:

- **Crashes on a full mesh do not hurt flooding.** The initiator sends the
  value directly to every node, so a crashed relay matters to nobody: naive
  flooding has validity 1 for every f.
- **Liars do.** With one liar out of ten nodes, naive flooding fools some
  correct node in a third of the runs (validity 0.66), and the more liars,
  the worse. Reliable flooding is no better: retransmissions protect against
  losses, not against lies.
- **Reliable flooding is expensive here**: 533 messages without faults, 81
  for naive flooding. `ackflood` retransmits every 5 time units, and with
  delays up to 10 an acknowledgement can take 20: many retransmissions are
  not needed (lesson 5, "How long to wait"). With a permanent crash it never
  ends (`terminated` 0, lesson 7): it retransmits to the crashed nodes until
  the horizon.
- **Bracha holds up to f = 3**, its F, under both crashes and liars, at the
  price of three rounds of messages (latency 20–28 instead of 6). From f = 4
  on, validity is 0 — and agreement is still 1.00. Lesson 12 explains why
  that 1.00 is not good news.

## Reopening a run

A campaign tells you that some runs went wrong; to see why, reopen one. The
last part of `main` finds the first run of naive flooding with one liar
where validity failed, and runs it again with `c.One`:

```go
sim := c.One(r.Point, r.Replica)
```

`c.One(point, replica)` runs that replica of that point again, exactly, and
returns the simulator with its full trace: everything of lessons 2 and 10
applies.

```
naive, liar, f=1, replica 4: map[N0:hello N1:hello N2:evil N3:hello N4:hello N5:hello N6:evil N7:hello N8:hello N9:hello]
```

N9 is the liar (its own output means nothing, lesson 8); N2 and N6 received
its `evil` before the initiator's `hello`.

## Tests

`main_test.go` runs the campaign with 20 replications per point instead of
100, and checks the facts above: naive flooding has validity 1 under every
number of crashes, and less than 1 with one liar; reliable flooding never
terminates with a permanent crash; Bracha has validity 1 with up to three
liars.

## Exercises

1. Add n = 13 to the factor n (`experiment.Ints("n", 10, 13)`). Up to which
   f does Bracha hold now?
2. Add a third failure, `"silent"`, with `adversary.Silent{}`. How do the
   three algorithms behave, and how does it compare with `"crash"`?
3. Remove the option `"bracha"`, and replace the full mesh with a ring
   (`Network: experiment.Network{Size: "n", Topology: experiment.Ring}`).
   Which measures change under crashes, and why? Why can Bracha not run on
   a ring?
4. Look at `runs.jsonl` for the point (reliable, crash, f=1). What is
   `end_reason` for each run?

Next: [12. Reading the results](12-reading-the-results.md) — confidence
intervals, thresholds, and a trap.
