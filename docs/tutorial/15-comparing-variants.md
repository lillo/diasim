# 15. Comparing variants

A **variant** of an algorithm is a version that differs from it in one
choice: a parameter, such as a timeout, or a mechanism that is added or
removed. Designing an algorithm means making many such choices, and for
each one the question is the same: *is this variant better than that one,
and by how much?*

This lesson answers it for a choice made in lesson 5: how long reliable
flooding waits before retransmitting. You will see that comparing two
separate tables of results is not always enough, and how to compare the two
variants run by run instead.

The code is in
[`examples/tutorial/lesson15/`](../../examples/tutorial/lesson15): the
reliable flooding of lesson 6, with the retransmission interval as a field
of the configuration, `Retry`, and a campaign that compares two values of
it.

## The question

Lesson 5 set the retransmission interval to 11, longer than the longest
round trip, so that no retransmission is wasted. A shorter interval, say 4,
reacts faster when a message is lost or a node is down, but retransmits
also when the acknowledgement is simply on its way. So the two variants
are:

- `Retry: 11`: fewer messages, slower recovery;
- `Retry: 4`: more messages, faster recovery.

Both always deliver the value: the question is not whether they work, but
how much faster the second is, and at what price. And "faster" is about the
runs with failures, where the timing changes from run to run.

## The campaign

The campaign compares the two variants on a ring of 12 nodes, where a lost
message must be retransmitted (there is no other short path around it),
under two kinds of failure:

| Parameter | Meaning | Values |
|---|---|---|
| `failure` | what goes wrong | `loss`: 10% of the messages are lost; `crash`: a quarter of the nodes crash at random and recover |
| `n` | the number of nodes | 12 |
| `retry` | the retransmission interval: the variant | 4, 11 |

Each scenario runs 200 times. The measures:

| Measure | Question, on one run |
|---|---|
| `validity` | did every correct node deliver the value? |
| `latency_100` | by what time had *every* correct node delivered? |
| `on_time` | had every correct node delivered by t=20 (a deadline)? |
| `messages` | how many messages were sent? |

In DIASIM:

```go
experiment.Campaign{
	Name: "lesson15",
	Seed: 1,
	Parameters: []experiment.Parameter{
		experiment.Strings("failure", "loss", "crash"),
		experiment.Ints("n", 12),
		experiment.Ints("retry", 4, 11),
	},
	Build: run,
	...
}

func run(s experiment.Scenario) core.SimConfig {
	ids := core.IDs("N", s.Int("n"))
	cfg := core.SimConfig{
		Nodes:     ids,
		Topology:  topology.Ring(ids),
		Algorithm: &Flood{Initiator: "N0", Value: "hello", Retry: int64(s.Int("retry"))},
		Delay:     &core.SeededDelay{Min: 1, Max: 5},
		MaxTime:   1000,
	}
	switch fl := s.String("failure"); fl {
	case "loss":
		cfg.Loss = network.Bernoulli{P: 0.1}
	case "crash":
		cfg.Failures = &core.FailureConfig{NodeFailureRate: 0.25, ...}
	default:
		panic("unknown failure " + fl)
	}
	return cfg
}
```

What is new with respect to lesson 11:

- The variant is a parameter with numbers as values, `retry`, and its
  value goes straight into a field of the algorithm:
  `Retry: int64(s.Int("retry"))`. There is no `switch` on the algorithm:
  it is always our `Flood`.
- The topology is a ring, `topology.Ring(ids)`.
- The two failures are a loss model (`cfg.Loss`, lesson 4) and random
  crashes (`cfg.Failures` with a `core.FailureConfig`, lesson 4).

`on_time` is a measure written for this campaign:

```go
experiment.ProportionOf("on_time", onTime)

func onTime(r experiment.Run) bool {
	t, done := metrics.DeliveryLatency(r.Sim, r.Nodes, 1)
	return done && t <= 20
}
```

`experiment.ProportionOf` turns a function of a finished run into a yes/no
measure. The function receives the run `r`: `r.Sim` is its simulator and
`r.Nodes` its nodes. `metrics.DeliveryLatency(sim, nodes, 1)` returns the
time by which all the correct nodes delivered, and whether that happened at
all.

## The two variants, side by side

```bash
go run ./examples/tutorial/lesson15
```

The program first prints the table of the campaign:

```
| failure | n | retry | runs | validity | latency_100 | on_time | messages |
|---|---|---|---|---|---|---|---|
| loss | 12 | 4 | 200 | 1.00 [0.98, 1.00] | median 19 (200/200) | 0.68 [0.61, 0.74] | 55.96 ± 0.66 |
| loss | 12 | 11 | 200 | 1.00 [0.98, 1.00] | median 22 (200/200) | 0.41 [0.34, 0.47] | 30.33 ± 0.39 |
| crash | 12 | 4 | 200 | 1.00 [0.98, 1.00] | median 25 (200/200) | 0.17 [0.13, 0.23] | 63.02 ± 0.81 |
| crash | 12 | 11 | 200 | 1.00 [0.98, 1.00] | median 27 (200/200) | 0.10 [0.07, 0.16] | 31.83 ± 0.41 |
```

Both variants always deliver (validity 1). The shorter interval is faster
and costs about twice the messages.

With losses, `retry=4` meets the deadline in 68% of the runs, against 41%.
The two intervals, [0.61, 0.74] and [0.34, 0.47], are far apart: the
difference is clear.

With crashes, 17% against 10%. The intervals, [0.13, 0.23] and [0.07,
0.16], overlap. From these two rows alone, the two variants could have the
same probability of meeting the deadline, and the difference could be luck:
in the runs of `retry=4`, the crashes may have happened at less harmful
moments. To settle this, we need a better way to compare.

## Same runs, different variant

Recall from lesson 11 that every random choice of a run comes from the seed
of the campaign and the number of the replication. So replication 7 of
`retry=4` and replication 7 of `retry=11` start from the same random
choices: the same nodes crash at the same times, and the messages get the
same delays. The two runs differ because of the variant, and not because
of luck. (This holds as long as the two variants send the same messages; we
come back to it at the end.)

So we can compare the two variants run by run: replication 0 of one with
replication 0 of the other, replication 1 with replication 1, and so on.
Two runs with the same replication number form a **pair**. Using the same
random choices for both variants is called **common random numbers**.

The program prints the first 20 pairs under crashes: for each, whether
each variant met the deadline.

```
## On time, pair by pair, under crashes
replication  retry=4  retry=11
          0       no        no
          1       no        no
          2      yes        no  <- they differ
          3       no        no
          4       no        no
          5       no        no
          6      yes        no  <- they differ
          7       no        no
          8      yes       yes
          9       no        no
         10       no        no
         11       no        no
         12       no        no
         13      yes        no  <- they differ
         14       no        no
         15      yes       yes
         16      yes       yes
         17       no        no
         18      yes        no  <- they differ
         19       no        no

all 200 pairs: both on time 20, neither 164, only retry=4 15, only retry=11 1
```

In most pairs the two variants do the same: both meet the deadline, or
neither does. Those pairs say nothing about which variant is better: in
them, the crashes decided, not the variant. What matters are the pairs
where the two differ. In the first 20 there are four, and in all four
`retry=4` met the deadline and `retry=11` did not. Over all 200 pairs, the
two differ in 16: in 15 `retry=4` won, in 1 `retry=11` won.

## Could it be luck?

Suppose the two variants were equally good. Then, in a pair where they
differ, each would be equally likely to be the winner, like the toss of a
fair coin. So the question is: if you toss a fair coin 16 times, how likely
is a result as uneven as 15 to 1?

Very unlikely: the probability of a result at least that uneven, in either
direction, is 0.0005, about 1 in 2000. So we conclude that the variants are
not equally good: `retry=4` meets the deadline more often, also under
crashes. Compare 9 to 7: a fair coin gives a result at least that uneven
in 80% of the cases, so 9 to 7 would tell us nothing.

This calculation is **McNemar's test** (Q. McNemar, 1947). Its result,
0.0005 here, is called the **p-value**: the probability of a result at
least as uneven as the one observed, *if the two variants were equally
good*. A small p-value, say below 0.01, means that the difference is
unlikely to be luck.

The two separate rows of the table could not show the difference, because
each mixes two sources of variation: the luck of each run, and the effect
of the variant. The pairs remove the first.

## The paired comparison in DIASIM

DIASIM computes this for you, as an analysis (lesson 13). The campaign
declares one for each measure to compare:

```go
Analyses: []experiment.Analysis{
	experiment.Paired{Measure: "on_time", Parameter: "retry", A: 4, B: 11},
	experiment.Paired{Measure: "latency_100", Parameter: "retry", A: 4, B: 11},
	experiment.Paired{Measure: "messages", Parameter: "retry", A: 4, B: 11},
},
```

`experiment.Paired` compares two values, `A` and `B`, of a parameter. It
pairs replication r of A with replication r of B, for every r, and does so
separately for each value of the other parameters: here, once under losses
and once under crashes. `res.Print` shows its findings after the table:

```
- **paired 4 vs 11 on_time** failure=crash n=12: 200 pairs: only 4 holds in 15, only 11 in 1; McNemar p = 0.0005188
```

These are the numbers we found above: 15 pairs where only `retry=4` met the
deadline, 1 where only `retry=11` did, and the p-value.

### Comparing numbers

For a measure that is a number, such as the messages, each pair gives a
difference: the value of A minus the value of B. If the variants were
equally good, the differences would be positive and negative about equally
often, and by similar amounts. The **Wilcoxon signed-rank test** (F.
Wilcoxon, 1945) checks this, and gives a p-value with the same meaning as
above.

```
- **paired 4 vs 11 latency_100** failure=loss n=12: 200 pairs: 4 higher in 0, 11 higher in 123; Wilcoxon V = 0, p = 5.68e-22
- **paired 4 vs 11 messages** failure=loss n=12: 200 pairs: 4 higher in 200, 11 higher in 0; Wilcoxon V = 20100, p = 1.299e-34
```

With losses, `retry=4` is never slower than `retry=11` on the same run: it
is faster in 123 pairs, and equal in the other 77. Those are the runs where
no loss hit the path of the value, so the interval never mattered. And it
sends more messages in every one of the 200 pairs. (`V` is a number the
test computes on the way to the p-value; you can ignore it.)

## Limits

**Pairing fades.** Under crashes, the latency comparison says that
`retry=4` is slower than `retry=11` in 20 pairs:

```
- **paired 4 vs 11 latency_100** failure=crash n=12: 200 pairs: 4 higher in 20, 11 higher in 128; Wilcoxon V = 700, p = 2.324e-20
```

Why would a faster retransmission ever be slower? Because the two runs of a
pair share their random choices only while the two variants send the same
messages. Once `retry=4` sends an extra retransmission, every later message
of that node gets another delay (lesson 10), and from then on the two runs
have different luck. Pairing reduces the effect of luck; it does not remove
it.

**A p-value is not a size.** A small p-value says that a difference is
unlikely to be luck. It does not say that the difference is large, nor
that it matters. The messages differ with p = 10⁻³⁴, and the difference is
a factor of two. Meeting the deadline under crashes differs with
p = 0.0005, and the difference is 7 percentage points. Whether 7 points
are worth twice the messages is not a question of statistics: the campaign
gives you the numbers, and you make the choice.

**A large p-value does not prove the variants equal.** It only says that
these runs cannot tell them apart. With more runs, a small difference may
become visible.

## The code of the pairs

The pair view is printed by the function `pairs` in `main.go`. It reads
`res.Runs`, which holds one record per run (lesson 11). For each record of
the given failure and of the values 4 and 11 of `retry`, it notes whether
`on_time` held, by variant and by replication:

```go
met := map[int]map[int]bool{4: {}, 11: {}} // retry -> replica -> on time
for _, r := range res.Runs {
	m := met[r.Scenario.Int("retry")] // nil for any other value of retry
	if m != nil && r.Scenario.String("failure") == failure {
		m[r.Replica] = r.Obs["on_time"].Value == 1
	}
}
```

`r.Replica` is the number of the replication, and `r.Obs["on_time"]` is
what the measure observed on the run: for a yes/no measure, `Value` is 1
when it held and 0 when it did not. The rest of `pairs` prints the first
pairs and counts the four cases.

## Tests

`main_test.go` runs the campaign and checks what this lesson reads: under
crashes the two intervals of `on_time` overlap, and yet the paired test has
p < 0.01; and the difference in messages is significant under both
failures.

## Exercises

1. Add the value 7 to `retry`. Compare 7 and 11, then 4 and 7: where is the
   difference in latency, and where in messages?
2. Lower the deadline to 15, then raise it to 30. How does the comparison
   of `on_time` change?
3. Add the value 2000 to `retry`, beyond the horizon: no retransmission ever
   happens, and the algorithm is almost naive flooding. Compare it with 11:
   which measures differ, and is a paired test needed to see it?
4. Set `Replications: experiment.Replications{Min: 50}`. Does the paired
   test still find the difference of `on_time` under crashes? And the two
   separate intervals?

## The end

That is the end of the tutorial. You have written an algorithm, read its
trace, tested it, broken it with crashes and liars, fixed it, replayed its
failures, measured it, and compared two versions of it. The algorithms DIASIM includes —
[`examples/`](../../examples) — and the reference campaigns —
`go run ./cmd/broadcast`, `go run ./cmd/election` — are the next things to
read; the package documentation (`go doc diasim/pkg/core`) is the
reference.
