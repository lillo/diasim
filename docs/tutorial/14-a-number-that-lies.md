# 14. A number that lies

In lesson 13, Bracha's validity dropped from 1 to 0 at f = 4: beyond F = 3,
the correct nodes no longer all deliver `hello`. But in the table of lesson
11, at f = 4 and f = 5, Bracha's agreement stays at 1.00: in every run, no
two correct nodes delivered different values. A property that holds in
every run sounds like good news. This lesson shows that here it is not, and
how not to be fooled by such a number.

The code is in
[`examples/tutorial/lesson14/`](../../examples/tutorial/lesson14). The
campaign runs only Bracha, with f from 3 to 5, under crashes and under
liars.

```bash
go run ./examples/tutorial/lesson14
```

## Three measures

The campaign has three yes/no measures. Two are from lesson 11:

- `validity`: every correct node delivered `hello`;
- `agreement`: no two correct nodes delivered different values. It is the
  consistency of lesson 8.

The third is new: `safe`, given by `metrics.BroadcastSafe("N0", "hello")`.
It holds when, during the whole run, no correct node did anything the
specification of broadcast forbids: deliver a value the initiator N0 did
not send (integrity, lesson 8), deliver a value different from another
correct node (consistency), or deliver twice (no duplication).

```go
Measures: []experiment.Measure{
	metrics.Validity("hello"),
	metrics.AgreementOf(),
	metrics.BroadcastSafe("N0", "hello"),
},
```

## The table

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

At f = 3 all three measures are 1. Beyond it, validity is 0 and agreement
is 1 in all four rows. Only `safe` tells one of them apart: four liars.

## What happened in the runs

To see what is behind these numbers, the program reopens the first run of
three scenarios with `c.One` (lesson 11), and prints what each correct node
delivered at the end. The faulty nodes are the last f, so the correct ones
are the first 10 − f; `-` means that the node delivered nothing.

```
## What the correct nodes delivered, in the first run
crash, f=4: N0:- N1:- N2:- N3:- N4:- N5:-
liar, f=4: N0:evil N1:evil N2:evil N3:evil N4:evil N5:evil
liar, f=5: N0:- N1:- N2:- N3:- N4:-
```

Recall the thresholds of lesson 9, with n = 10 and F = 3: a node sends
READY after 7 ECHOs (more than (n + F)/2) or after 4 READYs (F + 1), and
delivers after 7 READYs (2F + 1).

**Four crashes: nobody delivered.** Six correct nodes are left. They send
six ECHO(hello), one fewer than the 7 needed to send READY. So nobody sends
READY, and nobody delivers.

**Five liars: nobody delivered.** A liar runs Bracha like a correct node;
only the values it sends change (lesson 8). It counts the ECHOs it receives
and its own: with five correct nodes, it counts six ECHO(hello), not
enough. So no node, correct or liar, sends READY, and nobody delivers.

**Four liars: everybody delivered the lie.** Now each liar counts six
ECHO(hello) from the correct nodes, and its own: seven. So it sends READY,
and the message leaves as READY(evil). The correct nodes receive four
READY(evil), which is F + 1. The rule of lesson 9 takes F + 1 READYs as
proof that some correct node saw enough ECHOs, so every correct node sends
READY(evil) too. Now there are ten READY(evil), more than 7, and every
correct node delivers `evil` — even N0, the initiator, which sent `hello`.
The rule was safe only with at most F liars.

So the agreement of 1.00 covers three very different situations:

| Situation | validity | agreement | safe |
|---|---|---|---|
| the broadcast worked (f = 3) | 1 | 1 | 1 |
| nothing happened (four crashes, five liars) | 0 | 1 | 1 |
| everybody agreed on a lie (four liars) | 0 | 1 | 0 |

When nothing happens, agreement holds because nobody delivered anything,
so nobody disagreed. A property that holds only because nothing happened
is said to hold **vacuously**.

## Safety and liveness

The properties of a specification are of two kinds:

- a **safety** property says that something bad never happens: two correct
  nodes never deliver different values (agreement); a correct node never
  delivers a value that was not sent (integrity);
- a **liveness** property says that something good happens in the end:
  every correct node delivers the value (validity).

A run where nothing happens satisfies every safety property: if nobody
does anything, nobody does anything wrong. So a safety measure alone cannot
tell "it worked" from "it did nothing". And a liveness measure alone cannot
tell "it did nothing" from "it did something wrong": validity is 0 in both
cases.

Read together, they can, as the last table shows. Hence two rules for
reading a campaign:

1. **Read safety and liveness together.** Next to every safety measure
   (agreement, safe), look at a liveness measure (validity, latency).
2. **Check what a measure means, not only its name.** "Agreement 1.00" was
   true, and it meant nothing.

## Tests

`main_test.go` runs the campaign and checks the table beyond F: validity 0
and agreement 1 in all four rows, `safe` 0 with four liars and 1 in the
other three.

## Exercises

1. Add `metrics.TotalityOf()` to the measures: in every run, either no
   correct node delivers or all of them do (lesson 9). Is it a safety or a
   liveness property? Does it hold vacuously where agreement does?
2. Add `metrics.Latency(1)` to the measures: the time by which every correct
   node delivered (lesson 11). What does it show in each of the three
   situations?
3. A single number for "how well does it do with faults" is the
   **coverage**: the fraction of all the runs with f > 0 where a measure
   held. Run the campaign with f from 1 to 5 (`experiment.Range("f", 1,
   5)`), and with `experiment.Options{Out: "results/lesson14"}` so that it
   writes its runs. Then compute the coverage with pydiasim (lesson 13):

   ```python
   import pydiasim as ds

   runs = ds.load("results/lesson14")
   print(ds.coverage(runs, "safe", over="f"))
   ```

   What is the coverage of `safe` under liars? And of `agreement`? What
   would it be with f from 1 to 3? Can a coverage describe an algorithm, or
   only a campaign?

Next: [15. Comparing variants](15-comparing-variants.md) — is one version
of an algorithm better than another?
