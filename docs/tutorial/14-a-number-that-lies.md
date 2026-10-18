# 14. A number that lies

In the table of lesson 11, Bracha's agreement is 1.00 at f = 4 and f = 5,
beyond its threshold F = 3: in every run, no two correct nodes delivered
different values. This lesson shows that here the number means nothing,
and how to notice.

The code is in
[`examples/tutorial/lesson14/`](../../examples/tutorial/lesson14): Bracha
alone, n = 10, f from 3 to 5, under crashes and under liars, with three
yes/no measures:

- `validity`: every correct node delivered `hello` (lesson 11);
- `agreement`: no two correct nodes delivered different values (lesson 11);
- `safe`, from `metrics.BroadcastSafe("N0", "hello")`: during the whole run,
  no correct node delivered a value N0 did not send, a value different from
  another correct node's, or twice.

```bash
go run ./examples/tutorial/lesson14
```

```
| algorithm | failure | n | f | runs | validity | agreement | safe |
|---|---|---|---|---|---|---|---|
| bracha | crash | 10 | 3 | 100 | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] |
| bracha | crash | 10 | 4 | 100 | 0.00 [0.00, 0.04] | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] |
| bracha | crash | 10 | 5 | 100 | 0.00 [0.00, 0.04] | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] |
| bracha | liar | 10 | 3 | 100 | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] |
| bracha | liar | 10 | 4 | 100 | 0.00 [0.00, 0.04] | 1.00 [0.96, 1.00] | 0.00 [0.00, 0.04] |
| bracha | liar | 10 | 5 | 100 | 0.00 [0.00, 0.04] | 1.00 [0.96, 1.00] | 1.00 [0.96, 1.00] |
```

Beyond f = 3, validity is 0 and agreement is 1 in all four rows. Only
`safe` tells one of them apart: four liars.

## What happened

The program reopens the first run of three scenarios with `c.One` (lesson
11) and prints what each correct node delivered (`-`: nothing):

```
## What the correct nodes delivered, in the first run
crash, f=4: N0:- N1:- N2:- N3:- N4:- N5:-
liar, f=4: N0:evil N1:evil N2:evil N3:evil N4:evil N5:evil
liar, f=5: N0:- N1:- N2:- N3:- N4:-
```

With n = 10 and F = 3, a node sends READY after 7 ECHOs or 4 READYs, and
delivers after 7 READYs (lesson 9).

- **Four crashes, five liars: nobody delivers.** No node counts 7
  ECHO(hello). With four crashes only six correct nodes are left; with five
  liars, a correct node counts five, and a liar six, its own included. So
  nobody sends READY.
- **Four liars: everybody delivers the lie.** A liar counts the six
  ECHO(hello) of the correct nodes and its own: seven. It sends READY, which
  leaves as READY(evil). Four READY(evil) are F + 1, which the rule of
  lesson 9 takes as proof that some correct node saw enough ECHOs: every
  correct node sends READY(evil) too, and then delivers `evil`, even N0,
  which sent `hello`.

So the same agreement of 1.00 covers three situations:

| Situation | validity | agreement | safe |
|---|---|---|---|
| the broadcast worked (f = 3) | 1 | 1 | 1 |
| nothing happened (four crashes, five liars) | 0 | 1 | 1 |
| everybody agreed on a lie (four liars) | 0 | 1 | 0 |

When nobody delivers, nobody disagrees: agreement holds **vacuously**.

## Safety and liveness

A **safety** property says that something bad never happens (agreement,
integrity); a **liveness** property says that something good happens in
the end (validity). A run where nothing happens satisfies every safety
property and no liveness property. So a safety measure alone cannot tell
"it worked" from "it did nothing", and a liveness measure alone cannot tell
"it did nothing" from "it did something wrong". Together they can, as the
table shows.

The rule: **next to every safety measure, read a liveness measure.**

## Tests

`main_test.go` runs the campaign and checks the table beyond F: validity 0
and agreement 1 in all four rows, `safe` 0 with four liars and 1 in the
other three.

## Exercises

1. Add `metrics.TotalityOf()`: either no correct node delivers or all of
   them do (lesson 9). Safety or liveness? Does it hold vacuously where
   agreement does?
2. Add `metrics.Latency(1)`, the time by which every correct node delivered
   (lesson 11). What does it show in each of the three situations?
3. The **coverage** of a measure is the fraction of all the runs with
   f > 0 where it held. Run the campaign with `experiment.Range("f", 1, 5)`
   and `experiment.Options{Out: "results/lesson14"}`, then compute it with
   pydiasim (lesson 13):

   ```python
   import pydiasim as ds

   runs = ds.load("results/lesson14")
   print(ds.coverage(runs, "safe", over="f"))
   ```

   What is the coverage of `safe` under liars, and of `agreement`? What
   would it be with f from 1 to 3? Does a coverage describe the algorithm,
   or the campaign?

Next: [15. Comparing variants](15-comparing-variants.md) — is one version
of an algorithm better than another?
