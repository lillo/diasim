# 15. Comparing variants

A **variant** of an algorithm differs from it in one choice: a parameter,
or a mechanism added or removed. This lesson compares two retransmission
intervals of the reliable flooding of lesson 6: `retry=11`, the interval of
lesson 5, longer than any round trip, and `retry=4`, which recovers faster
from a loss or a crash but also retransmits when the acknowledgement is
still on its way. Both always deliver. We want to know whether `retry=4`
is faster, whether the difference is statistically significant, and at what
cost.

The code is in
[`examples/tutorial/lesson15/`](../../examples/tutorial/lesson15).

## The campaign

A ring of 12 nodes, so that a lost message must be retransmitted; two
failures, `loss` (10% of the messages are lost) and `crash` (a quarter of
the nodes crash at random and recover); 200 runs per scenario. The variant
is a parameter whose value goes into a field of the algorithm:

```go
Parameters: []experiment.Parameter{
	experiment.Strings("failure", "loss", "crash"),
	experiment.Ints("n", 12),
	experiment.Ints("retry", 4, 11),
},
...
Algorithm: &Flood{Initiator: nodes.ID("N0"), Value: "hello", Retry: int64(s.Int("retry"))},
```

The measures are `validity`, `latency_100` (the time by which every correct
node delivered), `messages`, and `on_time`, every correct node delivered by
a deadline t = 20, a yes/no measure built with `experiment.ProportionOf`
from a function of the finished run:

```go
experiment.ProportionOf("on_time", onTime)

func onTime(r experiment.Run) bool {
	t, done := metrics.DeliveryLatency(r.Sim, r.Nodes, 1)
	return done && t <= 20
}
```

## Two rows of a table

```bash
go run ./examples/tutorial/lesson15
```

```
| failure | n | retry | runs | validity | latency_100 | on_time | messages |
|---|---|---|---|---|---|---|---|
| loss | 12 | 4 | 200 | 1.00 [0.98, 1.00] | median 19 (200/200) | 0.68 [0.61, 0.74] | 55.91 ± 0.65 |
| loss | 12 | 11 | 200 | 1.00 [0.98, 1.00] | median 22 (200/200) | 0.41 [0.34, 0.47] | 30.33 ± 0.39 |
| crash | 12 | 4 | 200 | 1.00 [0.98, 1.00] | median 25 (200/200) | 0.17 [0.12, 0.23] | 63.02 ± 0.75 |
| crash | 12 | 11 | 200 | 1.00 [0.98, 1.00] | median 28 (200/200) | 0.10 [0.07, 0.15] | 31.7 ± 0.43 |
```

`retry=4` is faster and sends about twice the messages. For `on_time` with
losses, 68% against 41%, the confidence intervals are disjoint. With
crashes, 17% against 10%, they overlap: from two independent estimates we
cannot tell whether the difference is significant.

## Paired comparison

The two rows come from different runs, with different crashes, and the
variation of the crashes hides the effect of the variant. A **paired
comparison** removes it. Every random choice of a run derives from the
seed and the replication number (lesson 11), so replication r of both
variants sees the same crashes and the same delays: this is called
**common random numbers**. Two runs with the same r form a **pair**, and
only the pairs where the variants differ say which one is better.

```
## On time, pair by pair, under crashes
replication  retry=4  retry=11
          0      yes       yes
          1       no        no
          2      yes       yes
          3       no        no
          4       no        no
          5      yes       yes
          6      yes       yes
          7       no        no
          8      yes        no  <- they differ
          9       no        no
         10       no        no
         11       no        no
         12       no        no
         13      yes       yes
         14       no        no
         15      yes       yes
         16       no        no
         17       no        no
         18       no        no
         19       no        no

all 200 pairs: both on time 20, neither 166, only retry=4 14, only retry=11 0
```

Over 200 pairs the variants differ in 14, and `retry=4` won all of them. (The view is printed by `pairs` in `main.go`, from `res.Runs`:
`r.Replica` is the replication, `r.Obs["on_time"].Value` is 1 when the
measure held.)

## Significance

14 pairs are few: is 14 to 0 **statistically significant**, or could it
happen by chance with two equally good variants? For paired yes/no
outcomes, the test is **McNemar's** (Q. McNemar, 1947). If the variants
were equally good, each pair where they differ would be won by either with
probability 1/2, like a coin toss; the test computes the probability of a
result at least as uneven as 14 to 0 under that assumption, the
**p-value**: here 0.0001. A p-value below 0.01 is usually taken as
significant, so `retry=4` meets the deadline more often under crashes too.
A count of 8 to 6 would have a p-value of 0.79: no conclusion.

For measures that are numbers, the paired test is the **Wilcoxon
signed-rank test** (F. Wilcoxon, 1945), on the differences within the
pairs.

## In pydiasim

The program writes its runs to `results/lesson15`. `ds.compare` pairs the
runs of two values of a parameter, separately for each value of the other
parameters, and applies McNemar's test to yes/no measures and Wilcoxon's to
numbers:

```python
import pydiasim as ds

runs = ds.load("results/lesson15")
for measure in ["on_time", "latency_100", "messages"]:
    print(f"## {measure}, retry=4 (a) against retry=11 (b)")
    print(ds.compare(runs, measure, "retry", 4, 11).to_string(), "\n")
```

```bash
python examples/tutorial/lesson15/compare.py
```

```
## on_time, retry=4 (a) against retry=11 (b)
            pairs  only_a  only_b             p
failure n                                      
loss    12    200      55       0  5.551115e-17
crash   12    200      14       0  1.220703e-04 

## latency_100, retry=4 (a) against retry=11 (b)
            pairs  a_higher  b_higher             p
failure n                                          
loss    12    200         0       124  3.838641e-22
crash   12    200        17       135  8.665802e-23 

## messages, retry=4 (a) against retry=11 (b)
            pairs  a_higher  b_higher             p
failure n                                          
loss    12    200       200         0  1.280182e-34
crash   12    200       200         0  1.263756e-34
```

The row `crash` of `on_time` is the count above. All the differences are
significant: `retry=4` is faster (with losses, never slower on the same
run) and sends more messages in every pair.

## Limits

- **Pairing fades.** Under crashes, `retry=4` is slower in 17 pairs: the two
  runs of a pair share their random choices only while the variants send
  the same messages, and after the first extra retransmission every later
  message of that node gets another delay (lesson 10).
- **Significance is not size.** The messages differ with p = 10⁻³⁴, by a
  factor of two; `on_time` under crashes with p = 0.0001, by 7 percentage
  points. Whether 7 points are worth twice the messages is a design choice,
  not a statistical one.
- **A large p-value does not prove the variants equal**: these runs cannot
  tell them apart, and more runs might.

## Tests

`main_test.go` runs the campaign and checks what this lesson reads: under
crashes the two intervals of `on_time` overlap, and yet the pairs differ 14
to 0; and `retry=4` sends more messages in every pair.

## Exercises

1. Add 7 to `retry`. Compare 7 with 11, then 4 with 7: where is the
   difference in latency, and where in messages?
2. Move the deadline to 15, then to 30. How does the comparison of
   `on_time` change?
3. Add 2000 to `retry`, beyond the horizon: no retransmission ever happens.
   Compare it with 11: which measures differ, and do you need a paired test
   to see it?
4. Set `Replications: experiment.Replications{Min: 50}`. Is the difference
   of `on_time` under crashes still significant with the paired test? Do the
   two intervals still overlap?

## The end

You have written an algorithm, read its trace, tested it, broken it with
crashes and liars, fixed it, replayed its failures, measured it, and
compared two versions of it. Next, read the algorithms in
[`examples/`](../../examples) and the reference campaigns
(`go run ./cmd/broadcast`, `go run ./cmd/election`); the reference is the
package documentation, starting from `go doc ./pkg/core`.
