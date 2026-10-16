# 12. How sure are we?

In the table of lesson 11, naive flooding with one liar has validity
`0.66 [0.56, 0.75]`: validity held in 66 runs out of 100. Does this mean
that the probability that validity holds is 0.66? Not exactly. Another 100
runs would give another number, maybe 61 or 70. This lesson explains how
far such a number can be from the truth, what the two numbers in brackets
say, and how many runs you need.

The code is in
[`examples/tutorial/lesson12/`](../../examples/tutorial/lesson12). It uses
the campaign of lesson 11 with liars only, and with validity as its only
measure.

```bash
go run ./examples/tutorial/lesson12
```

## The same scenario, more runs

The program first runs one scenario, naive flooding with one liar, three
times: with 10 runs, with 100 runs, and with 1000 runs. For each, it prints
how many runs held validity, the fraction, and the two numbers in brackets:

```
## Naive flooding, one liar
   10 runs: validity held in    8, fraction 0.80, interval [0.49, 0.94]
  100 runs: validity held in   66, fraction 0.66, interval [0.56, 0.75]
 1000 runs: validity held in  694, fraction 0.69, interval [0.66, 0.72]
```

Two things change as the runs grow:

- **The fraction moves**: 0.80, then 0.66, then 0.69. With 10 runs, 8
  successes is partly luck: two more failures, and the fraction would be
  0.60.
- **The range in brackets gets narrower**: from 0.45 wide with 10 runs, to
  0.19 with 100, to 0.06 with 1000. And each range contains the fractions
  found with more runs.

The fraction is our best guess of the probability; the range says how much
we trust the guess.

## What the range says

The fraction of the runs where a property held is an **estimate** of the
probability that it holds. An estimate is never exact, because it comes from
a finite number of runs.

The range in brackets is a **confidence interval**. It is computed from the
runs, and it contains the true probability with a chosen confidence, here
95%. More precisely: if you ran the whole campaign again many times, with
different random choices, and computed the interval each time, 95% of those
intervals would contain the true probability.

So the line with 1000 runs says: the probability that validity holds, for
naive flooding with one liar, is between 0.66 and 0.72, with 95%
confidence.

More runs give a narrower interval. To make it about three times narrower,
you need ten times the runs, as the lines with 100 and 1000 runs show. One
more decimal digit of precision costs about a hundred times the runs.

## When every run succeeds

Then the program runs Bracha with three liars, 100 times:

```
## Bracha, three liars
  100 runs: validity held in  100, fraction 1.00, interval [0.96, 1.00]
```

Validity held in every run. Yet the interval is not [1.00, 1.00]: a
probability of failure up to 4% would still be compatible with what we saw.
So 100 runs without a failure do not mean "it never fails". They mean "it
fails with probability at most 4%, with 95% confidence, *under these delays
and these faults*". To say more, you need more runs.

DIASIM computes this interval with a formula suited to fractions near 0 and
1, where distributed algorithms often are: the **Wilson interval** (E. B.
Wilson, 1927). The formula you may know from a statistics course, "the
fraction ± 1.96 standard errors", would give [1.00, 1.00] here, that is,
certainty from 100 runs; and for 8 runs out of 10 it would give an upper end
above 1.

## Numbers

A measure that is a number, such as the messages, has an interval too. In
lesson 11 reliable flooding without faults sent `532.9 ± 3.5` messages: the
average over the runs is 532.9, and with 95% confidence the true average is
between 529.4 and 536.4.

## How many runs?

The width of an interval depends on the number of runs, and also on the
fraction itself. With 100 runs, Bracha's 1.00 has an interval 0.04 wide;
naive flooding's 0.66 has one 0.19 wide. A fraction near 0.5 is the hardest
to pin down, because the runs disagree the most; a fraction near 0 or 1 is
the easiest.

So the same number of runs for every scenario wastes runs where the answer
is clear, and gives too few where it is not. A better way is to run every
scenario a few times, look at the intervals, and add runs only where an
interval is still too wide. This is called **sequential stopping**. In
DIASIM it is a setting of the replications:

```go
experiment.Replications{Min: 100, Max: 1000, HalfWidth: 0.05}
```

- `Min: 100`: every scenario first gets 100 runs;
- `HalfWidth: 0.05`: the goal is an interval no wider than ±0.05 around the
  fraction;
- `Max: 1000`: no scenario gets more than 1000 runs, even if the goal is not
  reached.

After each batch of `Min` runs, every scenario whose yes/no measures still
have an interval wider than the goal gets another batch.

The last part of the program runs naive flooding with 0 to 5 liars this
way, and prints the table of the campaign:

```
| algorithm | failure | n | f | runs | validity |
|---|---|---|---|---|---|
| naive | liar | 10 | 0 | 100 | 1.00 [0.96, 1.00] |
| naive | liar | 10 | 1 | 400 | 0.68 [0.64, 0.73] |
| naive | liar | 10 | 2 | 400 | 0.50 [0.45, 0.55] |
| naive | liar | 10 | 3 | 400 | 0.39 [0.34, 0.43] |
| naive | liar | 10 | 4 | 400 | 0.30 [0.26, 0.35] |
| naive | liar | 10 | 5 | 400 | 0.27 [0.23, 0.32] |
```

The column `runs` shows the effect. Without liars, validity holds in every
run: the interval is narrow after 100 runs, and the scenario stops there.
With liars, the fractions are between 0.27 and 0.68, and each scenario needs
400 runs to reach ±0.05.

## A Monte Carlo estimate, and its limit

What a campaign does has a name: it is a **Monte Carlo estimate**. To learn
the probability of an event, you repeat the random experiment many times
and count how often the event happens. Here the experiment is a run, and
its random choices are the delays, the crash times and the choices of the
liars, all drawn from the seed and the number of the run.

Two consequences follow.

First, the estimate is about the random choices the campaign makes, and
only about those. Delays between 1 and 10, the liars of lesson 8, the
faulty nodes chosen as the campaign says: with other delays or another
adversary, the probability can be different.

Second, rare events stay invisible. Suppose an algorithm fails once in a
million runs. With 100 runs, you will almost certainly see no failure at
all, and the interval only says "at most 4%". When every run succeeds, the
upper end of the probability of failure is about 4 divided by the number of
runs. To claim "less than one in a million", you need about 4 million runs
without a single failure. For events that rare, counting is not enough:
targeted runs (lesson 3) and adversaries (lesson 8) look for the bad
executions on purpose, instead of waiting to meet them by chance.

## The code

The program declares one campaign, with three arguments:

```go
func campaign(algorithm string, f experiment.Parameter, reps experiment.Replications) experiment.Campaign {
	return experiment.Campaign{
		Name: "lesson12",
		Seed: 1,
		Parameters: []experiment.Parameter{
			experiment.Strings("algorithm", algorithm),
			experiment.Strings("failure", "liar"),
			experiment.Ints("n", 10),
			f,
		},
		Build:        run,
		Measures:     []experiment.Measure{metrics.Validity("hello")},
		Replications: reps,
	}
}
```

The algorithm, the values of `f` and the replications are arguments, so
that the three parts of the program can use the same declaration. `run` is
the function of lesson 11.

The first two parts need a single scenario, and read its result:

```go
func validity(algorithm string, f int, runs int) experiment.Stat {
	c := campaign(algorithm, experiment.Ints("f", f), experiment.Replications{Min: runs})
	res, err := c.Run(experiment.Options{})
	...
	return res.Cells[0].Stats["validity"]
}
```

`res.Cells` holds one cell per scenario, here only one. A cell has the
statistics of its scenario, one per measure, in `Stats`. For a yes/no
measure, the field `Prop` holds the numbers that the program prints:
`Successes` (the runs where it held), `N` (the runs), `P` (the fraction),
and `Lo` and `Hi` (the two ends of the interval).

## Tests

`main_test.go` checks what this lesson reads: with more runs the interval
gets narrower; Bracha's 100 runs out of 100 give a lower end below 1; and
sequential stopping gives 100 runs to the scenario without liars, and more
to the one with two liars.

## Exercises

1. Run Bracha with three liars 50 times (`validity("bracha", 3, 50)`).
   Every run succeeds. What is the lower end of the interval? Can you claim
   that validity holds with probability at least 0.95? How many runs
   without failure do you need for that claim?
2. Change `HalfWidth` to 0.02. How many runs does each scenario get now? And
   with `Max: 500`?
3. Run naive flooding with one liar 10 times with different seeds of the
   campaign (`Seed: 2`, `Seed: 3`, …). How much does the fraction change?
   Does each interval contain 0.69?

Next: [13. How many faults does it tolerate?](13-how-many-faults.md) — the
threshold of an algorithm, measured and compared with the theory.
