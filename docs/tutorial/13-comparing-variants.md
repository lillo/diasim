# 13. Comparing variants

A **variant** of an algorithm is a version that differs from it in one
choice: a parameter, such as a timeout, or a mechanism that is added or
removed. Designing an algorithm means making many such choices, and for
each one the question is the same: *is this variant better than that one,
and by how much?*

This lesson answers it for a choice made in lesson 5: how long reliable
flooding waits before retransmitting. You will see why comparing two
variants is harder than it looks, and how to do it right with a **paired
comparison**.

The code is in
[`examples/tutorial/lesson13/`](../../examples/tutorial/lesson13): the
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

## Why comparing is hard

The obvious way is to run each variant many times, as in lessons 11 and 12,
and compare the two fractions with their intervals. If the intervals do not
overlap, the variants differ. But if the difference is small compared to the
variation from run to run, the two intervals overlap, and nothing can be
said: one variant may have been luckier — in its runs, the crashes happened
at less harmful moments.

### The idea: same luck, different variant

To compare two running shoes, you do not give one pair to a fast runner and
the other to a slow one: you give both pairs to the same runners, and
compare each runner with themselves. The differences between runners cancel
out, and what remains is the difference between the shoes.

A **paired comparison** does the same with runs. Each run of variant A is
paired with a run of variant B that has the same random choices: the same
nodes crash at the same times, and the messages get the same delays. Each
pair is a controlled experiment — same luck, different variant — and the
comparison looks at the differences *within* the pairs.

DIASIM makes this possible because every random choice comes from the seed
and the replication number (lesson 11). Replication 7 of variant A and
replication 7 of variant B start from the same random choices: this is
called **common random numbers**. As long as the two variants send the same
messages, every message gets the same delay. The two runs differ only where
the variants behave differently — after a loss, when the shorter interval
retransmits first.

### Telling a difference from chance

For a yes/no measure — "did every node have the value by t=20?" — a pair
can *agree*, when both runs say yes or both say no, or *disagree*, when one
says yes and the other no. The pairs that agree say nothing about which
variant is better: in them the luck decided, not the variant. Only the
**discordant pairs** count.

If the two variants were equally good, each discordant pair would favour A
or B with the same probability, like a fair coin. So the question becomes:
is the split of the discordant pairs too lopsided for a fair coin? With 16
discordant pairs, a 15-to-1 split is very unlikely for a fair coin, a 9-to-7
split is not. This is **McNemar's test** (Q. McNemar, 1947). Its result is a
**p-value**: the probability of a split at least as lopsided as the
observed one, *if the variants were equal*. A small p-value — below 0.01,
say — means that the difference is unlikely to be chance.

For a number — latency, messages — the test looks at the differences A − B
of the pairs, and asks whether they lean to one side more than chance would
explain: the **Wilcoxon signed-rank test** (F. Wilcoxon, 1945).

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
	Name: "lesson13",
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
go run ./examples/tutorial/lesson13
```

```
| failure | n | retry | runs | validity | latency_100 | on_time | messages |
|---|---|---|---|---|---|---|---|
| loss  | 12 |  4 | 200 | 1.00 [0.98, 1.00] | median 19 (200/200) | 0.68 [0.61, 0.74] | 55.96 ± 0.66 |
| loss  | 12 | 11 | 200 | 1.00 [0.98, 1.00] | median 22 (200/200) | 0.41 [0.34, 0.47] | 30.33 ± 0.39 |
| crash | 12 |  4 | 200 | 1.00 [0.98, 1.00] | median 25 (200/200) | 0.17 [0.13, 0.23] | 63.02 ± 0.81 |
| crash | 12 | 11 | 200 | 1.00 [0.98, 1.00] | median 27 (200/200) | 0.10 [0.07, 0.16] | 31.83 ± 0.41 |
```

Both variants always deliver (validity 1). The shorter interval is faster
and costs about twice the messages.

With losses, `retry=4` meets the deadline in 68% of the runs against 41%:
the two intervals are far apart, and the difference is clear.

With crashes, 17% against 10%. The intervals, [0.13, 0.23] and [0.07, 0.16],
overlap. Looked at separately, the two variants could have the same
probability of meeting the deadline, and the difference be due to luck.
This is the case the paired comparison is for.

## The paired comparison

A paired comparison is an analysis (lesson 12), declared for each measure
to compare:

```go
Analyses: []experiment.Analysis{
	experiment.Paired{Measure: "on_time", Parameter: "retry", A: 4, B: 11},
	experiment.Paired{Measure: "latency_100", Parameter: "retry", A: 4, B: 11},
	experiment.Paired{Measure: "messages", Parameter: "retry", A: 4, B: 11},
},
```

`experiment.Paired` compares two values, `A` and `B`, of a parameter: it pairs
replication r of A with replication r of B, for every r, separately for
each value of the other parameters. It uses McNemar's test for yes/no measures
and Wilcoxon's for numbers.

```
paired 4 vs 11 on_time failure=crash n=12: 200 pairs: only 4 holds in 15, only 11 in 1; McNemar p = 0.0005188
```

Under crashes, 16 of the 200 pairs are discordant: in 15 only `retry=4`
met the deadline, in 1 only `retry=11`. For a fair coin a split this
lopsided has probability 0.0005: the shorter interval does meet the deadline
more often, also under crashes. The separate intervals could not show it,
because they mix two sources of variation — the luck of each run and the
effect of the interval. Pairing removes the first.

For the numbers:

```
paired 4 vs 11 latency_100 failure=loss n=12: 200 pairs: 4 higher in 0, 11 higher in 123; Wilcoxon V = 0, p = 5.68e-22
paired 4 vs 11 messages failure=loss n=12: 200 pairs: 4 higher in 200, 11 higher in 0; Wilcoxon V = 20100, p = 1.299e-34
```

With losses, `retry=4` is never slower than `retry=11` on the same run: in
123 pairs it is faster, in the other 77 the two are equal — the runs where
no loss hit the path of the value, so the interval never mattered. And it
sends more messages in every one of the 200 pairs.

## Limits

**Pairing fades.** Under crashes the latency comparison says that `retry=4`
is slower in 20 pairs. Why would a faster retransmission ever be slower?
Because common random numbers last only while the two variants send the
same messages. Once `retry=4` sends an extra retransmission, every later
message of that node gets another delay (lesson 10), and from then on the
two runs have different luck. Pairing reduces the noise; it does not remove
it.

**A p-value is not a size.** A small p-value says that a difference is
unlikely to be chance — not that it is large, nor that it matters. Messages
differ with p = 10⁻³⁴, and the difference is a factor of two; meeting the
deadline under crashes differs with p = 0.0005, and the difference is 7
percentage points. Whether 7 points are worth twice the messages is not a
statistical question: the campaign gives you the numbers, you make the
choice.

**A large p-value does not prove the variants equal**: only that these runs
cannot tell them apart. With more runs, a small difference may become
visible.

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
failures, and measured it. The algorithms DIASIM includes —
[`examples/`](../../examples) — and the reference campaigns —
`go run ./cmd/broadcast`, `go run ./cmd/election` — are the next things to
read; the package documentation (`go doc diasim/pkg/core`) is the
reference.
