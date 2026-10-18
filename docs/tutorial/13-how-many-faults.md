# 13. How many faults does it tolerate?

Bracha's algorithm promises validity as long as at most F nodes are faulty,
with n > 3F (lesson 9). With n = 10 nodes, F = 3. Does our implementation
keep this promise? And how many faulty nodes do the two floodings tolerate,
which promise nothing?

The answer to each question is a single number: the **threshold** of the
algorithm. This lesson finds it first by eye, from a small grid of numbers,
and then computes it from the runs of the campaign, in Python.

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
  matters to nobody.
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

The fractions are only estimates, so the rule does not compare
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
where the property stops holding in most runs. So the two can be put side
by side. The difference f\* − F is called the **gap**.

The gap is a heuristic, not a proof: it tells you when to look for a
problem, but it cannot tell you that there is none.

- A **negative gap**, a property that fails before F, is a warning: a bug,
  or an assumption of the theory that the runs do not satisfy. Look at the
  runs that fail; lesson 10 shows how to replay one.
- A **positive gap**, a property that holds beyond F, is a warning too when
  the theoretical threshold is tight, that is, when some execution with more
  than F faults is known to break the property, as for Bracha. The campaign
  did not find that execution: usually the adversary is too weak, or the
  scenarios are too few.
- A **gap of 0** means only that the campaign found nothing wrong. The
  theory speaks of *every* execution with at most F faults. The campaign
  ran a few hundred, with one adversary, one n and one delay model, and its
  threshold counts what holds in most runs, not in all of them. A bug that
  shows up only in a rare schedule, or only against a smarter adversary,
  leaves the gap at 0.

Proving that an implementation is correct takes other tools: a proof, or a
model checker that explores every execution of a small instance. A campaign
tells you whether the implementation behaves as the theory predicts in the
executions it tried. That is cheap, and often enough to find bugs, but it
is evidence, not proof.

## Computing it from the runs

A campaign writes what every measure observed on every run to `runs.jsonl`:
the program of this lesson writes it to `results/lesson13`.
The threshold, like any other analysis after the runs, is computed from
this file. DIASIM does this part in Python, the usual language for data
analysis, with the package **pydiasim**, which is in the repository. It
reads the runs of a campaign into a table, and it has a few functions for
the analyses that come back in every campaign; the statistics come from
standard Python libraries (statsmodels and scipy).

### Installing pydiasim

You need Python 3.10 or newer. From the root of the repository, create a
virtual environment, an isolated set of Python packages for this project,
and install pydiasim in it:

```bash
python3 -m venv .venv
. .venv/bin/activate
pip install -e ./pydiasim
```

`pip` also installs the libraries pydiasim needs. You do this once; in a
new terminal, only the second line is needed again, to activate the
environment.

### The script

`thresholds.py` computes the thresholds:

```python
import pydiasim as ds

runs = ds.load("results/lesson13")
t = ds.threshold(runs, "validity", over="f", level=0.5).reset_index()

# Bracha's theoretical threshold is F = (n - 1) / 3; the floodings have none.
t["theory"] = ((t["n"] - 1) // 3).where(t["algorithm"] == "bracha").astype("Int64")
t["gap"] = t["fstar"] - t["theory"]
print(t.to_string(index=False))
```

Line by line:

- `ds.load("results/lesson13")` reads the runs of the campaign into a
  table, a **DataFrame** of the pandas library: one row per run, with one
  column for each parameter (`algorithm`, `failure`, `n`, `f`) and one for
  each measure (`validity`, 1 or 0).
- `ds.threshold(runs, "validity", over="f", level=0.5)` applies the rule:
  for the measure `validity`, as the parameter `f` grows, at the level
  0.5. It groups the runs that differ only in `f`: here, one group for each
  algorithm and kind of failure, the rows of the grid. For each group it
  computes the interval at each f, and finds f\*. The result is a table
  with one row per group; `reset_index()` turns the columns of the group
  into ordinary columns.
- The next line adds a column `theory`: (n − 1)/3 where the algorithm is
  Bracha, and nothing (`<NA>`) elsewhere. `where` keeps a value only where
  the condition holds; `astype("Int64")` keeps the column as integers.
- `t["gap"]` is the difference between the measured and the theoretical
  threshold.

```bash
go run ./examples/tutorial/lesson13
python examples/tutorial/lesson13/thresholds.py
```

```
algorithm failure  n  fstar  largest  theory  gap
    naive   crash 10      5        5    <NA> <NA>
    naive    liar 10      1        5    <NA> <NA>
 reliable   crash 10      5        5    <NA> <NA>
 reliable    liar 10      1        5    <NA> <NA>
   bracha   crash 10      3        5       3    0
   bracha    liar 10      3        5       3    0
```

These are the thresholds we found by eye. The column `largest` is the
largest f the campaign ran: when `fstar` equals it, as for the floodings
under crashes, the threshold is "at least 5". For Bracha, the gap is 0
under crashes and under liars: in these runs our implementation behaves as
the theory predicts, and the campaign gives no reason to suspect it. This
is not a proof that the implementation is correct; it is the check that
tells you when to look closer.

The grid itself is printed by the function `grid` in `main.go`. It reads
each cell with `res.Cell`, which returns the cell of a scenario, and prints
one number of its statistic of validity: `Prop.P`, the fraction, or
`Prop.Lo`, the lower end of the interval.

## Tests

`main_test.go` runs the campaign and checks, on the lower ends of the
grid, the six thresholds above.

## Exercises

1. At the level 0.95, the threshold says up to where a property holds
   *reliably*, not just in most runs. Change the level in `thresholds.py`
   and run it again. Which thresholds change, and why? You do not need to
   run the campaign again: the analysis reads the runs that are already in
   `results/lesson13`. For a campaign that takes hours, this matters.
2. Set the replications to `experiment.Replications{Min: 50}` in
   `main.go`, run it, and compute the thresholds at the level 0.95. What
   does the table say for Bracha? (Recall exercise 1 of lesson 12.)
3. In `run`, configure Bracha for F = 2 instead of (n − 1)/3, and change
   the theory in `thresholds.py` to 2 for Bracha. What are Bracha's
   thresholds now, under crashes and under liars? Is the gap still 0?
4. `runs` is an ordinary pandas DataFrame. Print
   `runs.groupby(["algorithm", "failure", "f"])["validity"].mean()`: what
   do you get, and where did you see these numbers before?

Next: [14. A number that lies](14-a-number-that-lies.md) — what Bracha does
beyond its threshold, and a measure that hides it.
