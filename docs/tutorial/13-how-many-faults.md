# 13. How many faults does it tolerate?

Bracha's algorithm promises validity as long as at most F nodes are faulty,
with n > 3F (lesson 9). With n = 10 nodes, F = 3. Does our implementation
keep this promise? And how many faulty nodes do the two floodings tolerate,
which promise nothing?

The answer to each question is a single number: the **threshold** of the
algorithm. This lesson finds it first by eye, from a small grid of numbers,
and then with DIASIM.

The code is in
[`examples/tutorial/lesson13/`](../../examples/tutorial/lesson13). The
campaign is the one of lesson 11, with two changes: validity is its only
measure, and the replications use sequential stopping, as in lesson 12.

```bash
go run ./examples/tutorial/lesson13
```

## Validity as f grows

The program first prints the fraction of the runs where validity held, as a
grid: one row for each algorithm and kind of failure, one column for each
number f of faulty nodes.

```
## Fraction of the runs where validity held
                     f=0   f=1   f=2   f=3   f=4   f=5
naive, crash        1.00  1.00  1.00  1.00  1.00  1.00
naive, liar         1.00  0.68  0.50  0.39  0.30  0.27
reliable, crash     1.00  1.00  1.00  1.00  1.00  1.00
reliable, liar      1.00  0.70  0.52  0.40  0.34  0.31
bracha, crash       1.00  1.00  1.00  1.00  0.00  0.00
bracha, liar        1.00  1.00  1.00  1.00  0.00  0.00
```

Read the rows one at a time:

- **The two floodings under crashes** always deliver. On a full mesh the
  initiator sends the value to every node directly, so a crashed node
  matters to nobody (lesson 11).
- **The two floodings under liars** get worse little by little: 0.68 with
  one liar, 0.50 with two, 0.27 with five. Each liar is one more chance that
  a correct node hears `evil` before `hello`.
- **Bracha**, under crashes and under liars, holds in every run up to
  f = 3, and in no run from f = 4 on. The drop is sudden, not gradual: up to
  F, the votes of the correct nodes are enough to reach each threshold of
  lesson 9; beyond F, they are not.

So by eye: Bracha tolerates 3 faulty nodes, as the theory says; the
floodings tolerate 5 crashes, and one or two liars, depending on how strict
we are. To turn "by eye" into a number, we need a precise rule.

## The rule

The **threshold** f\* is the largest f such that the property still holds
at that f and at every smaller f.

"At every smaller f" matters: a property that fails with two liars and
holds with three by luck should not count as tolerating three.

"Holds" needs a definition, since most fractions are neither 0 nor 1. Here
we take: it holds *in most runs*, that is, with probability at least 0.5.
This number, 0.5, is called the **level**.

The fractions are only estimates (lesson 12), so the rule does not compare
the fraction with the level, but the lower end of its interval: we want to
be confident that the probability is at least 0.5. The program prints these
lower ends too:

```
## Lower end of its interval
                     f=0   f=1   f=2   f=3   f=4   f=5
naive, crash        0.96  0.96  0.96  0.96  0.96  0.96
naive, liar         0.96  0.64  0.45  0.34  0.26  0.23
reliable, crash     0.96  0.96  0.96  0.96  0.96  0.96
reliable, liar      0.96  0.65  0.47  0.36  0.30  0.27
bracha, crash       0.96  0.96  0.96  0.96  0.00  0.00
bracha, liar        0.96  0.96  0.96  0.96  0.00  0.00
```

To find f\* in a row, move from f = 0 to the right, and stop at the first
number below 0.5; f\* is the column before it.

- Naive flooding with liars: 0.96, 0.64, then 0.45. The fraction at f = 2
  is 0.50, but we cannot be confident that it is at least 0.5. So f\* = 1.
- Bracha: 0.96 up to f = 3, then 0.00. So f\* = 3.
- The floodings under crashes: no number is below 0.5, so f\* = 5. Here it
  means "at least 5": a threshold cannot be larger than the largest f you
  ran.

## Comparing with the theory

Why the level 0.5? Because a theoretical threshold, such as Bracha's F,
says where a property stops holding, and at 0.5 the measured threshold says
where the property stops holding in most runs. So the two can be compared.
The difference f\* − F is called the **gap**. A gap of 0 means that the
implementation tolerates exactly what the theory says; a negative gap would
point to a bug, or to an assumption of the theory that the runs do not
satisfy.

## Computing it with DIASIM

DIASIM applies the rule for you. The rule is an **analysis**: a computation
over the results of all the scenarios, made after the runs. The campaign
declares its analyses in the field `Analyses`:

```go
Analyses: []experiment.Analysis{
	experiment.Threshold{Measure: "validity", Over: "f", Level: 0.5, Theory: brachaF},
},
```

`experiment.Threshold` finds the threshold:

- `Measure: "validity"`: of the measure `validity`, which must be yes/no;
- `Over: "f"`: as the parameter `f` grows;
- `Level: 0.5`: the level of the rule;
- `Theory: brachaF`: a function that gives the theoretical threshold of a
  scenario, to compute the gap. It is optional.

The analysis groups the scenarios that differ only in `f`: here, one group
for each algorithm and kind of failure, the rows of the grid. It finds f\*
in each group.

`brachaF` returns Bracha's F, (n − 1)/3, and −1 for the floodings, which
have no theoretical threshold:

```go
func brachaF(s experiment.Scenario) int {
	if s.String("algorithm") == "bracha" {
		return (s.Int("n") - 1) / 3
	}
	return -1
}
```

The results of the analyses are called **findings**, and are in
`res.Findings`. The program prints each with its group:

```go
for _, f := range res.Findings {
	fmt.Printf("%s: %s\n", f.Group, f.Text)
}
```

```
## Thresholds
algorithm=naive failure=crash n=10: f* = 5
algorithm=naive failure=liar n=10: f* = 1
algorithm=reliable failure=crash n=10: f* = 5
algorithm=reliable failure=liar n=10: f* = 1
algorithm=bracha failure=crash n=10: f* = 3, theory 3, gap +0
algorithm=bracha failure=liar n=10: f* = 3, theory 3, gap +0
```

These are the thresholds we found by eye. For Bracha, the gap is 0 under
crashes and under liars: our implementation keeps the promise of the
theory. This is how a campaign checks an implementation against the theory.

The grid itself is printed by the function `grid` in `main.go`. It reads
each cell with `res.Cell`, which returns the cell of a scenario, and prints
one number of its statistic of validity: `Prop.P`, the fraction, or
`Prop.Lo`, the lower end of the interval.

## Tests

`main_test.go` runs the campaign and checks the six thresholds above, and
that Bracha's gap is 0.

## Exercises

1. At the level 0.95, the threshold says up to where a property holds
   *reliably*, not just in most runs. Which thresholds change, and why?
   You do not need to run the campaign again: the program writes its runs
   to `results/lesson13`, and an analysis can be recomputed from them. Add
   to the end of `main`:

   ```go
   c.Analyses = []experiment.Analysis{
   	experiment.Threshold{Measure: "validity", Over: "f", Level: 0.95, Theory: brachaF},
   }
   res, err = c.Reanalyze("results/lesson13")
   ```

   and print the findings again. `c.Reanalyze` reads the runs in the
   directory and recomputes the statistics and the analyses, without
   running anything. For a campaign that takes hours, this matters.
2. Set the replications to `experiment.Replications{Min: 50}` and the
   level to 0.95. What do the findings say for Bracha? (Recall exercise 1
   of lesson 12.)
3. In `run`, configure Bracha for F = 2 instead of (n − 1)/3, and make
   `brachaF` return 2 for Bracha. What are Bracha's thresholds now, under
   crashes and under liars? Is the gap still 0?

Next: [14. A number that lies](14-a-number-that-lies.md) — what Bracha does
beyond its threshold, and a measure that hides it.
