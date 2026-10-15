si capisce molto poco

# 13. Comparing variants

varianti di cosa? 

The last kind of question is a comparison: *is this variant better than that
one?* Lesson 5 chose a retransmission interval of 11, longer than the
longest round trip, so that no retransmission is wasted. A shorter interval
reacts faster to a loss or a crash, and wastes messages. How much faster,
and at what price? Both variants deliver the value, so the question is not
whether they work, but by how much they differ — and the difference may be
smaller than the noise of the runs.

In this lesson you compare the two intervals on the same runs, with a
**paired comparison**, and see why pairing finds differences that two
separate intervals cannot.

The code is in
[`examples/tutorial/lesson13/`](../../examples/tutorial/lesson13): the
reliable flooding of lesson 6, with the interval as a field of the
configuration, `Retry`, and a campaign that compares `Retry: 4` and
`Retry: 11`.

## The campaign

```go
experiment.Campaign{
	Name: "lesson13",
	Seed: 1,
	Factors: []experiment.Factor{
		failure,
		experiment.Ints("n", 12),
		experiment.Ints("retry", 4, 11),
	},
	Network: experiment.Network{Size: "n", Topology: experiment.Ring},
	Algorithm: experiment.AlgorithmFunc(func(p experiment.Point) core.Algorithm {
		return &Flood{Initiator: "N0", Value: "hello", Retry: int64(p.Int("retry"))}
	}),
	Faults: failure,
	...
}
```

What is new with respect to lesson 11:

- The variant is a plain integer factor, `retry`, with levels 4 and 11. The
  algorithm is not a choice among options but a single function,
  `experiment.AlgorithmFunc`, which reads the level from the point.
- The network is a ring of 12 nodes (`experiment.Ring`), where a lost
  message must be retransmitted: there is no other path that goes around it
  quickly.
- The two failures are `"loss"`, 10% of the messages lost
  (`faults.Lossy(network.Bernoulli{P: 0.1})`), and `"crash"`, a quarter of
  the nodes crashing and recovering at random (`faults.Failures` with a
  `core.FailureConfig`, lesson 4).

The measures:

```go
Measures: []experiment.Measure{
	metrics.Validity("hello"),
	metrics.Latency(1),
	experiment.ProportionOf("on_time", onTime),
	experiment.Messages(),
},
```

`metrics.Latency(1)` is the time by which *every* correct node has
delivered. `on_time` is a measure written for this campaign: a deadline.
`experiment.ProportionOf` turns a function of a finished run into a
proportion:

```go
func onTime(r experiment.Run) bool {
	t, done := metrics.DeliveryLatency(r.Sim, r.Nodes, 1)
	return done && t <= 20
}
```

`r` is the finished run: `r.Sim` its simulator, `r.Nodes` its nodes.
`metrics.DeliveryLatency` is the function behind `metrics.Latency`: it
returns the time by which a fraction of the correct nodes delivered, and
whether that happened at all. `on_time` holds when every correct node had
the value by t=20.

## Same replica, same luck

Lesson 11 noted that replication r of every point uses the same seed and the
same replication number. So replica 7 of `retry=4` and replica 7 of
`retry=11` start from the same random choices: the same nodes crash at the
same times, and as long as the two variants send the same messages, every
message gets the same delay and the same fate. The two runs differ only
where the variants behave differently — after a loss, when the shorter
interval retransmits first. This is called **common random numbers**, and
it makes each pair of runs a controlled experiment: same luck, different
algorithm.

## The table

```
| failure | n | retry | runs | validity | latency_100 | on_time | messages |
|---|---|---|---|---|---|---|---|
| loss  | 12 |  4 | 200 | 1.00 [0.98, 1.00] | median 19 (200/200) | 0.68 [0.61, 0.74] | 55.96 ± 0.66 |
| loss  | 12 | 11 | 200 | 1.00 [0.98, 1.00] | median 22 (200/200) | 0.41 [0.34, 0.47] | 30.33 ± 0.39 |
| crash | 12 |  4 | 200 | 1.00 [0.98, 1.00] | median 25 (200/200) | 0.17 [0.13, 0.23] | 63.02 ± 0.81 |
| crash | 12 | 11 | 200 | 1.00 [0.98, 1.00] | median 27 (200/200) | 0.10 [0.07, 0.16] | 31.83 ± 0.41 |
```

Both variants always deliver (validity 1). The shorter interval is faster
and costs about twice the messages. With losses, it meets the deadline in
68% of the runs against 41%: the intervals are far apart, the difference is
clear.

With crashes, 17% against 10%. The two intervals, [0.13, 0.23] and
[0.07, 0.16], overlap: looked at separately, the two points could have the
same probability, and the difference be noise. Two separate intervals cannot
settle it.

## Paired comparisons

The comparison is declared as an analysis:

```go
Analyses: []experiment.Analysis{
	experiment.Paired{Measure: "on_time", Factor: "retry", A: 4, B: 11},
	experiment.Paired{Measure: "latency_100", Factor: "retry", A: 4, B: 11},
	experiment.Paired{Measure: "messages", Factor: "retry", A: 4, B: 11},
},
```

`experiment.Paired` compares two levels, `A` and `B`, of a factor, on the
same replicas: it puts side by side replica r of A and replica r of B, for
every r, and asks whether the differences between the two are more than
chance.

```
paired 4 vs 11 on_time failure=crash n=12: 200 pairs: only 4 holds in 15, only 11 in 1; McNemar p = 0.0005188
```

For a proportion, a pair can agree — both on time, or both late — or
disagree. The pairs that agree say nothing about which variant is better:
in them the luck decided, not the interval. The test looks only at the
**discordant pairs**: here 16, of which 15 favour `retry=4` and 1
`retry=11`. If the two variants were equally good, each discordant pair
would go either way with probability 1/2, like a coin; 15 out of 16 is very
unlikely for a fair coin. This is **McNemar's test** (Q. McNemar, 1947), and
p is the probability of a result at least this lopsided if the variants
were equal: 0.0005. The shorter interval meets the deadline more often,
also under crashes.

The separate intervals failed because they mix two sources of variation:
the luck of each run — which nodes crash, and when — and the effect of the
interval. Pairing removes the first: both variants get the same luck, and
what remains is the effect.

For numbers — latency, messages — the test is the **Wilcoxon signed-rank
test** (F. Wilcoxon, 1945) on the differences A − B of the pairs:

```
paired 4 vs 11 latency_100 failure=loss n=12: 200 pairs: 4 higher in 0, 11 higher in 123; Wilcoxon V = 0, p = 5.68e-22
paired 4 vs 11 messages failure=loss n=12: 200 pairs: 4 higher in 200, 11 higher in 0; Wilcoxon V = 20100, p = 1.299e-34
```

With losses, `retry=4` is never slower than `retry=11` on the same run: 123
runs are faster, the other 77 are equal — the runs where no loss hit the
path of the value, and the interval never mattered. It sends more messages
in every one of the 200 runs.

Under crashes the latency comparison says that `retry=4` is slower in 20
pairs. Why would a faster retransmission ever be slower? Because common
random numbers last only while the two variants send the same messages.
Once `retry=4` sends an extra retransmission, every later message of that
node draws another delay, and from then on the two runs have different luck.
Pairing reduces the noise; it does not remove it.

## Reading a p-value

A small p says that the difference is unlikely to be chance — not that it
is large, nor that it matters. Messages differ with p = 10⁻³⁴, and the
difference is a factor of two; on-time delivery under crashes differs with
p = 0.0005, and the difference is 7 percentage points. Whether 7 points of
on-time delivery are worth twice the messages is not a statistical
question: the campaign gives you the numbers, you make the choice.

And a large p does not prove the variants equal: only that these runs
cannot tell them apart. With more runs, a small difference may become
visible.

## Tests

`main_test.go` runs the campaign and checks what this lesson reads: under
crashes the two intervals of `on_time` overlap, and yet the paired test has
p < 0.01; and the difference in messages is significant under both
failures.

## Exercises

1. Add `retry` level 7. Compare 7 and 11, then 4 and 7: where is the
   difference in latency, and where in messages?
2. Lower the deadline to 15, then raise it to 30. How does the comparison
   of `on_time` change?
3. Add the level `retry` 2000, beyond the horizon: no retransmission ever
   happens, and the algorithm is almost naive flooding. Compare it with 11:
   which measures differ, and is a paired test needed to see it?
4. Set `Replications: experiment.Replications{Min: 50}`. Does the paired
   test still find the difference of `on_time` under crashes? And the two
   separate intervals?

That is the end of the tutorial. You have written an algorithm, read its
trace, tested it, broken it with crashes and liars, fixed it, replayed its
failures, and measured it. The algorithms DIASIM includes —
[`examples/`](../../examples) — and the reference campaigns —
`go run ./cmd/broadcast`, `go run ./cmd/election` — are the next things to
read; the package documentation (`go doc diasim/pkg/core`) is the
reference.
