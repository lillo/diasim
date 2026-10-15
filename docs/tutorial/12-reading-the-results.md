# 12. Reading the results

The campaign of lesson 11 produced a table of numbers. This lesson is about
reading it right, through four questions:

1. how precise is each number?
2. how many runs does a claim need?
3. up to how many faulty nodes does an algorithm still work?
4. can a good-looking number hide a failure?

Each question is answered first in general, then on our campaign.

The code is in
[`examples/tutorial/lesson12/`](../../examples/tutorial/lesson12): the
campaign of lesson 11, to which we add what each section needs.

```bash
go run ./examples/tutorial/lesson12
```

## How precise is a number?

### The idea

Think of a coin that you suspect is not fair, and that you toss 100 times:
it shows heads 66 times. The probability of heads is probably about 0.66,
but not exactly: another 100 tosses might give 61, or 70. The fraction you
observed is an **estimate** of the true probability, and an estimate is
never exact. How far can it be from the truth?

A **confidence interval** answers this. It is a range of probabilities —
here, for instance, from 0.56 to 0.75 — computed from the observations,
such that the true probability is inside it with a chosen confidence,
usually 95%. More precisely: if you repeated the whole experiment many
times, and computed the interval each time, 95% of those intervals would
contain the true probability. The more tosses, the narrower the interval.

### On our campaign

A run of a campaign is a coin toss: a yes/no measure, such as validity, is
heads or tails on each run, and the fraction of the runs where it holds
estimates the probability that it holds. The table shows the interval in
brackets:

```
| naive | liar | 10 | 1 | 400 | 0.68 [0.64, 0.73] | ...
```

Naive flooding with one liar: validity held in 68% of the 400 runs of this
scenario. With 95% confidence, the probability that validity holds, in
this scenario, is between 0.64 and 0.73. (Why 400 runs here, and 100 in
lesson 11, is explained in the next section.)

The interval DIASIM computes is the **Wilson score interval** (E. B.
Wilson, 1927). The formula you may know from a statistics course, "the
fraction ± 1.96 standard errors", fails exactly where distributed
algorithms live: at 0 and at 1. With 100 runs out of 100, that formula
gives [1, 1] — certainty from a finite number of runs. Wilson's interval
gives [0.96, 1.00]:

```
| bracha | liar | 10 | 3 | 100 | 1.00 [0.96, 1.00] | ...
```

Validity held in every run, but a probability of failure up to 4% is still
compatible with what we saw. So 100 runs without failure do not mean "it
never fails": they mean "it fails with probability at most 4%, with 95%
confidence, *under these delays and these faults*".

For numbers, such as the messages, the table shows the average and the
half-width of its interval: `532.9 ± 3.5` means that the true average is
between 529.4 and 536.4, with 95% confidence.

## How many runs does a claim need?

### The idea

The width of an interval depends on the number of runs, and on the fraction
itself: near 0.5 the observations vary the most, and many runs are needed;
near 0 or 1 fewer are enough. So instead of fixing the number of runs in
advance, a campaign can add runs where the interval is still too wide, and
stop where it is narrow enough. This is called **sequential stopping**.

The number of runs also limits what you can claim. To claim "it holds with
probability at least 0.95", the lower end of the interval must be at least
0.95. With 50 runs out of 50, Wilson's lower end is 0.929: not enough, even
with no failure at all. With every run successful, the lower end reaches
0.95 only from 73 runs.

### On our campaign

The campaign of this lesson declares:

```go
Replications: experiment.Replications{Min: 100, Max: 1000, HalfWidth: 0.05},
```

- `Min: 100` runs every scenario at least 100 times;
- `HalfWidth: 0.05` asks for intervals no wider than ±0.05;
- `Max: 1000` is the most runs a scenario can get.

After each batch of 100 runs, a scenario whose yes/no measures still have
an interval wider than ±0.05 gets another batch. The scenarios where a
property always or never holds are settled with 100 runs; those near 0.5
get about 400:

```
| naive | liar | 10 | 2 | 400 | 0.50 [0.45, 0.55] | ...
```

## Up to how many faulty nodes does it work?

### The idea

As the number f of faulty nodes grows, a property holds less and less
often. The **threshold** f\* of an algorithm is the largest f up to which the
property still holds — "holds" meaning: with probability at least a chosen
level, at that f and at every smaller one. Since probabilities are only
estimated, "with probability at least 0.5" is checked on the interval: its
lower end must be at least 0.5.

The level says what f\* means:

- at **0.5**, f\* is where the property *collapses*: beyond it, the property
  fails more often than it holds. This is what a theoretical threshold, such
  as Bracha's F, predicts;
- at **0.95**, f\* is up to where the property holds *reliably*: a stricter
  claim, which needs more runs (73 at least, as above) and is lowered by
  any rare failure.

When the theory gives a threshold, the **gap** f\* − F compares the
measured one with it. A gap of 0 means that the implementation tolerates
exactly what the theory says.

### On our campaign

A threshold is computed by an **analysis**: a computation over the results
of all the scenarios, declared in the field `Analyses` of the campaign:

```go
Analyses: []experiment.Analysis{
	experiment.Threshold{Measure: "validity", Over: "f", Level: 0.5, Theory: brachaF},
	...
},
```

`experiment.Threshold` looks at the measure `validity` along the parameter
`f`, separately for each combination of the other parameters — each
algorithm, each failure — and finds f\* at the given `Level`. `Theory`
gives the theoretical threshold to compare with: Bracha's F, (n − 1)/3 = 3;
for the two floodings, which promise nothing under liars, none (`-1`):

```go
func brachaF(s experiment.Scenario) int {
	if s.String("algorithm") == "bracha" {
		return (s.Int("n") - 1) / 3
	}
	return -1
}
```

The results of the analyses — the **findings** — are printed after the
table:

```
threshold validity at 0.50 algorithm=naive failure=liar n=10: f* = 1
threshold validity at 0.50 algorithm=bracha failure=crash n=10: f* = 3, theory 3, gap +0
threshold validity at 0.50 algorithm=bracha failure=liar n=10: f* = 3, theory 3, gap +0
threshold validity at 0.50 algorithm=naive failure=crash n=10: f* = 5
```

- Bracha's measured threshold is its theoretical one, under crashes and
  under liars: the gap is 0. This is how a campaign checks an
  implementation against the theory.
- Naive flooding with liars has f\* = 1: with one liar, validity still holds
  in most runs (0.68); with two, no longer (0.50, whose lower end is 0.45).
- Naive flooding with crashes has f\* = 5, the largest f of the campaign. It
  means "at least 5": a threshold cannot be larger than the values you ran.

## Changing the analyses after the runs

The analyses are computed from the runs, so they can be changed without
running anything again: `results/lesson12/runs.jsonl` holds what every
measure observed on every run. `c.Reanalyze` reads it and recomputes the
statistics and the analyses. The last part of `main` adds two analyses,
and reanalyses:

```go
c.Analyses = append(c.Analyses,
	experiment.Threshold{Measure: "validity", Over: "f", Theory: brachaF},
	experiment.Coverage{Measure: "safe", Over: "f"},
)
res, err = c.Reanalyze("results/lesson12")
```

The declaration must be the one that ran — same parameters, same measures —
but the analyses may differ. The first new analysis is the threshold at the
default level, 0.95:

```
threshold validity at 0.95, algorithm=naive failure=liar n=10: f* = 0
threshold validity at 0.95, algorithm=bracha failure=liar n=10: f* = 3, theory 3, gap +0
```

Naive flooding holds reliably only without liars; Bracha holds reliably up
to F. For a campaign that takes hours, this is the difference between
running it again and reading it again. The second new analysis is the
subject of the next section.

## Can a good-looking number hide a failure?

### Coverage

**Coverage** is the probability that a run *with faults* still satisfies a
measure: it pools all the runs with f > 0 into one number. It is declared
as an analysis too:

```go
experiment.Coverage{Measure: "agreement", Over: "f"},
```

```
coverage agreement, algorithm=naive failure=liar n=10: 0.428 [0.407, 0.450] (857/2000 runs with faults)
coverage agreement, algorithm=bracha failure=liar n=10: 1.000 [0.992, 1.000] (500/500 runs with faults)
```

Bracha keeps agreement in all 500 runs with liars, up to f = 5 — beyond its
F. It looks perfect.

### The trap

Look at the rows of the table beyond F:

```
| bracha | crash | 10 | 4 | 100 | 0.00 [0.00, 0.04] | 1.00 [0.96, 1.00] | censored (0/100) | ...
| bracha | liar  | 10 | 4 | 100 | 0.00 [0.00, 0.04] | 1.00 [0.96, 1.00] | median 30 (100/100) | ...
| bracha | liar  | 10 | 5 | 100 | 0.00 [0.00, 0.04] | 1.00 [0.96, 1.00] | censored (0/100) | ...
```

Validity is 0 and agreement 1.00 in all three, for two different reasons,
and neither is good news:

- **Nobody delivered.** With four crashed nodes, six correct ones remain:
  fewer than the 2F + 1 = 7 READYs needed to deliver. The latency is
  `censored (0/100)`: in no run did the correct nodes deliver. Agreement —
  *no two correct nodes deliver different values* — holds *vacuously*:
  nobody delivered anything, so nobody disagreed. The same happens with
  five liars.
- **Everybody delivered the lie.** With four liars the latency is observed
  in every run, but validity is 0: the correct nodes delivered, all the same
  value, and it was not `hello`. Four liars send READY(evil), and four is
  F + 1: the rule of lesson 9 that lets a node join F + 1 READYs takes it
  as proof that some correct node saw enough ECHOs, and the correct nodes
  join. They agree — on `evil`.

So agreement alone cannot tell "it worked" from "it did nothing" or "it
agreed on a lie". The campaign of this lesson therefore adds a measure:

```go
metrics.BroadcastSafe("N0", "hello"),
```

`safe` holds when no safety property of broadcast is violated during the
run — in particular, when no correct node delivers a value the correct
initiator did not send. Its coverage, the second analysis added above,
tells the truth that agreement hides:

```
coverage safe, algorithm=bracha failure=liar n=10: 0.800 [0.763, 0.833] (400/500 runs with faults)
```

The 100 runs out of 500 that are not safe are exactly those with four
liars. With five, nobody delivers, and the run is safe again — safe and
useless.

### Three rules

1. **Read safety and liveness together.** A safety property (agreement,
   safe) holds vacuously when nothing happens; a liveness property
   (validity, latency) says whether something happened. Neither is enough
   alone.
2. **Check what a measure means, not only its name.** "Agreement 1.00" was
   true, and meant nothing.
3. **A coverage depends on the values it pools.** Bracha's 0.800 pools
   f = 1 … 5, and two of those values are beyond its F. With f up to 3 only,
   it would be 1.000; with f up to 9, much lower. A coverage is a number
   about a campaign, not about an algorithm.

## Tests

`main_test.go` runs the campaign with all four analyses, and checks the
findings this lesson reads: Bracha's threshold is 3 at both levels (0.5 and 0.95), with gap
0, under crashes and liars; under liars its agreement coverage is 1, and its
safe coverage is less than 1.

## Exercises

1. Set `Min: 50` and `Max: 50` and run again. What do the thresholds at 0.95
   say now, and why?
2. Add `metrics.TotalityOf()` to the measures. Which rows does it change?
   Is it vacuous where agreement is?
3. Change `f` to `experiment.Range("f", 0, 3)`. What is Bracha's safe
   coverage now? And the threshold of naive flooding under crashes?
4. Add n = 13 (`experiment.Ints("n", 10, 13)`) and f up to 6. Does the gap
   of Bracha stay 0? At which f does it agree on the lie?

Next: [13. Comparing variants](13-comparing-variants.md) — is one version
of an algorithm better than another?
