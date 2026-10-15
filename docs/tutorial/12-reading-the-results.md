La presentazione non mi sembra lineare per uno studente che vede queste cose per la prima volta.

# 12. Reading the results

Lesson 11 produced a table of numbers. This lesson is about reading it
right: what an interval means, how many runs a claim needs, how to find the
number of faults an algorithm tolerates — and how a measure can look perfect
while the algorithm fails.

The code is in
[`examples/tutorial/lesson12/`](../../examples/tutorial/lesson12): the
campaign of lesson 11 with three changes — a new measure, a different number
of replications, and **analyses**, which read the results across the points.

```bash
go run ./examples/tutorial/lesson12
```

## Confidence intervals

Questa nozione va spiegata bene: prima l'idea e poi la spiegazione sull'esempio

Every proportion comes with an interval:

```
| bracha | liar | 10 | 3 | 100 | 1.00 [0.96, 1.00] | ...
| naive  | liar | 10 | 1 | 400 | 0.68 [0.64, 0.73] | ...
```

The runs of a point are a sample: 100 runs, each with its own random
delays. The fraction of runs where validity held, 0.68, estimates the
*probability* that it holds — the fraction we would see with infinitely
many runs. The interval says how far the estimate can be from it: with 95%
confidence, the probability is between 0.64 and 0.73. More runs, narrower
interval.

The interval is a **Wilson score interval** (E. B. Wilson, 1927). It is used
instead of the textbook "p ± 1.96 standard errors" because that formula fails
exactly where distributed algorithms live: at 0 and at 1. With 100 runs out
of 100, the textbook interval is [1, 1] — certainty from a finite sample.
Wilson's is [0.96, 1.00]: the property held every time, but a probability of
failure up to 4% is still compatible with what we saw.

This is the quantitative form of lesson 3's warning: 100 passing runs do not
mean "never fails". They mean "fails with probability at most 4%, at 95%
confidence, *under this model of faults and delays*".

## How many runs

The campaign of this lesson declares:

```go
Replications: experiment.Replications{Min: 100, Max: 1000, HalfWidth: 0.05},
```

`Min: 100` runs every point at least 100 times. `Max` and `HalfWidth` turn
on **sequential stopping**: after each batch of `Min` runs, a point whose
proportions still have an interval wider than ±0.05 gets another batch, up to
`Max`. The runs go where the uncertainty is. The points where a property
always or never holds are settled with 100 runs; those near 0.5 need about
400, and get them:

```
| naive | liar | 10 | 2 | 400 | 0.50 [0.45, 0.55] | ...
```

Why at least 100? With 50 runs out of 50, Wilson's lower bound is 0.929:
not enough to say "at least 0.95", even with no failure at all. With all
runs successful, the lower bound reaches 0.95 only from 73 runs. Lesson 11
used 100 runs; with 50, the analysis at 0.95 below would find nothing.

## Thresholds

The question "up to how many faults does it hold?" is answered by an
analysis, declared in `Analyses`:

```go
experiment.Threshold{Measure: "validity", Over: "f", Level: 0.5, Theory: brachaF},
```

`Threshold` looks at the measure `validity` along the factor `f`, for each
combination of the other factors — each algorithm, each failure — and finds
**f\***: the largest f up to which validity holds with probability at least
`Level`, at that f and at every smaller one. "Holds with probability at
least 0.5" means: the lower bound of its interval is at least 0.5.

`Theory` gives the theoretical threshold, to compare with: Bracha's F,
(n − 1)/3 = 3; for the two floodings, which promise nothing under liars,
none (`-1`):

```go
func brachaF(p experiment.Point) int {
	if p.String("algorithm") == "bracha" {
		return (p.Int("n") - 1) / 3
	}
	return -1
}
```

The findings are printed after the table:

```
threshold validity at 0.50 algorithm=naive failure=liar n=10: f* = 1
threshold validity at 0.50 algorithm=bracha failure=crash n=10: f* = 3, theory 3, gap +0
threshold validity at 0.50 algorithm=bracha failure=liar n=10: f* = 3, theory 3, gap +0
threshold validity at 0.50 algorithm=naive failure=crash n=10: f* = 5
```

- Bracha's measured threshold is its theoretical one, under crashes and
  under liars: the **gap** f\* − F is 0. This is how a campaign checks an
  implementation against the theory.
- Naive flooding with liars has f\* = 1: with one liar, validity still holds
  in most runs (0.68); with two, no longer (0.50, whose lower bound is
  0.45).
- Naive flooding with crashes has f\* = 5: the largest f of the campaign.
  It means "at least 5": a threshold cannot be larger than the levels you
  ran.

The **level** says what f\* means. At 0.5, f\* is where the property
*collapses*: what a theoretical threshold predicts. At 0.95 — the default —
it is up to where the property holds *reliably*: a stricter claim, which
needs more runs (73 at least, as above) and is lowered by any rare failure,
even one caused by the horizon.

## Changing the analyses after the runs

The analyses are computed from the runs, so they can be changed without
running anything again. `runs.jsonl` holds every observation of every run,
and `Reanalyze` recomputes the aggregates and the analyses from it:

```go
c.Analyses = append(c.Analyses,
	experiment.Threshold{Measure: "validity", Over: "f", Theory: brachaF},
	experiment.Coverage{Measure: "safe", Over: "f"},
)
res, err = c.Reanalyze("results/lesson12")
```

The declaration must be the one that ran — same factors, same measures —
but the analyses may differ. With the threshold at 0.95:

```
threshold validity at 0.95, algorithm=naive failure=liar n=10: f* = 0
threshold validity at 0.95, algorithm=bracha failure=liar n=10: f* = 3, theory 3, gap +0
```

Naive flooding holds reliably only without liars; Bracha holds reliably up
to F. For a campaign of hours, this is the difference between rerunning it
and reading it again.

## Coverage, and a trap

The second analysis is **coverage**: the probability that a run *with
faults* still satisfies a measure, pooling every f > 0.

```go
experiment.Coverage{Measure: "agreement", Over: "f"},
```

```
coverage agreement, algorithm=naive failure=liar n=10: 0.428 [0.407, 0.450] (857/2000 runs with faults)
coverage agreement, algorithm=bracha failure=liar n=10: 1.000 [0.992, 1.000] (500/500 runs with faults)
```

Bracha keeps agreement in all 500 runs with liars, up to f = 5 — beyond its
F. It looks perfect. Look at the rows of the table:

```
| bracha | crash | 10 | 4 | 100 | 0.00 [0.00, 0.04] | 1.00 [0.96, 1.00] | censored (0/100) | ...
| bracha | liar  | 10 | 4 | 100 | 0.00 [0.00, 0.04] | 1.00 [0.96, 1.00] | median 30 (100/100) | ...
| bracha | liar  | 10 | 5 | 100 | 0.00 [0.00, 0.04] | 1.00 [0.96, 1.00] | censored (0/100) | ...
```

Agreement is 1.00 in all three, for two different reasons, and neither is
good news:

- **Nobody delivered.** With four crashed nodes, six correct ones remain:
  fewer than the 2F + 1 = 7 READYs needed to deliver. The latency is
  `censored (0/100)`: in no run did the correct nodes deliver. Agreement —
  *no two correct nodes deliver different values* — holds *vacuously*:
  nobody delivered anything, so nobody disagreed. The same with five liars.
- **Everybody delivered the lie.** With four liars the latency is observed
  in every run, but validity is 0: the correct nodes delivered, all the same
  value, and it was not `hello`. Four liars send READY(evil), and four is
  F + 1: the amplification rule of lesson 9 takes it as proof that some
  correct node saw enough ECHOs, and the correct nodes join. They agree —
  on `evil`.

So agreement alone cannot tell "it worked" from "it did nothing" or "it
agreed on a lie". That is why this campaign adds a measure:

```go
metrics.BroadcastSafe("N0", "hello"),
```

`safe` holds when no safety property of broadcast is violated during the
run — in particular, no correct node delivers a value the correct initiator
did not send. Its coverage tells the truth that agreement hides:

```
coverage safe, algorithm=bracha failure=liar n=10: 0.800 [0.763, 0.833] (400/500 runs with faults)
```

The 100 runs out of 500 that are not safe are exactly those with four
liars. With five, nobody delivers, and the run is safe again — safe and
useless.

Three rules come out of this:

1. **Read safety and liveness together.** A safety property (agreement,
   safe) holds vacuously when nothing happens; a liveness property (validity,
   latency) says whether something happened. Neither is enough alone.
2. **Check the measure, not only its name.** "Agreement 1.00" was true, and
   meant nothing.
3. **A coverage depends on the levels it pools.** Bracha's 0.800 pools
   f = 1 … 5, and two of those levels are beyond its F. With f up to 3 only,
   it would be 1.000; with f up to 9, much lower. A coverage is a number
   about a campaign, not about an algorithm.

## Tests

`main_test.go` runs the campaign with all four analyses, and checks the
findings this lesson reads: Bracha's threshold is 3 at both levels, with gap
0, under crashes and liars; under liars its agreement coverage is 1, and its
safe coverage is less than 1.

## Exercises

1. Set `Min: 50` and `Max: 50` and rerun. What do the thresholds at 0.95
   say now, and why?
2. Add `metrics.TotalityOf()` to the measures. Which rows does it change?
   Is it vacuous where agreement is?
3. Change `f` to `experiment.Range("f", 0, 3)`. What is Bracha's safe
   coverage now? And the threshold of naive flooding under crashes?
4. Add n = 13 (`experiment.Ints("n", 10, 13)`) and f up to 6. Does the gap
   of Bracha stay 0? At which f does it agree on the lie?

Next: [13. Comparing variants](13-comparing-variants.md) — two variants on
the same runs.
