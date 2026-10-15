# 10. Replaying a run

Perché fai questo riferimento in avanti a qualcosa che non è stato ancora presentato?
Devi spiegare meglio lo scopo della lezioni senza fare troppi riferimenti esterni.

A test over many seeds, or a campaign (lesson 11), tells you that some run
went wrong. Then the work starts: you have to look at that run, understand
it, change the code, and check that the change fixes it. Lesson 2 said that
a run is a seed you can run again. This lesson shows the limit of that
promise, and the tool that goes beyond it: **replay**.

The code is in
[`examples/tutorial/lesson10/`](../../examples/tutorial/lesson10). The
algorithm is the reliable flooding of lesson 5, with its bug — a restarted
node forgets that it delivered — and the fix of lesson 6 behind two
configuration fields, `Remember` and `KeepValue`, to try it out.

## The run that went wrong

`main` runs the flooding of lesson 5 on a ring of eight nodes, with a
quarter of the nodes crashing at random, and looks for the first seed with a
violation:

```go
func firstFailing(ids []core.NodeID) int64 {
	for seed := int64(1); ; seed++ {
		sim := core.New(config(ids, seed))
		sim.Run()
		if len(sim.Violations()) > 0 {
			return seed
		}
	}
}
```

It finds seed 3, runs it again with a JSON Lines sink (lesson 2), and saves
the trace in `results/lesson10.jsonl`:

```
seed 3: [{19 N0 deliver output more than once} {35 N1 deliver output more than once}]
```

A `Violation` lists the time, the node and what went wrong: N0 delivered
twice at t=19, N1 at t=35. The saved trace shows why, with `cmd/trace`:

```bash
go run ./cmd/trace -node N0 -level info results/lesson10.jsonl
```

```
t=0     N0    start
              output deliver = hello
...
t=3     N0    ✗ CRASH
t=5     N0    ✗ N1#1 from N1 dropped: node crashed
t=19    N0    ↺ RECOVER (clean restart)
t=19    N0    start
              output deliver = hello
              ⚠ violation: deliver output more than once
...
t=30    N0    timer retry fires
t=35    N1    ← N0#5 from N0  FLOOD(hello)
              output deliver = hello
              ⚠ violation: deliver output more than once
```

The two bugs of lesson 6: N0 restarts at t=19 and delivers again; N1, which
crashed at t=10 and recovered at t=28, has forgotten the value, and delivers
it again when N0 retransmits it.

## Why the seed is not enough

Non si capisce cosa vuoi dire. il discorso è contorto.

The seed reproduces the run only as long as nothing else changes. The random
choices — the delay of each message, which nodes crash and when — are drawn
one after the other from the random streams of the seed: if the code changes
the order or the number of the draws, every later choice changes. A fix that
sends one more message draws one more delay, and every later message of that
node gets another delay: the run that follows is another run. If the bug
disappears, you do not know whether the fix fixed it, or whether the new run
simply does not reach the bad case. The same happens if you change the delay
model, the failure model, or DIASIM itself.

## Replay

Non puoi dire che il meccanismo di replay riesegue la traccia di uno specifico run
tenendo conto di tutte le scelte e azioni fatte?

Replay takes the simulator's choices from the trace of the recorded run,
instead of drawing them. The choices are called **decisions**: the delay of
every message, the schedule of crashes and recoveries, the Byzantine nodes.
Every one of them is in the trace (the `MSG_SCHED` and `SCHEDULE` records,
at level `DEBUG`), and `core.DecisionsFrom` extracts them:

```go
func replay(cfg core.SimConfig, path string) *core.Simulator {
	recs, err := trace.ReadJSONFile(path)
	if err != nil {
		panic(err)
	}
	decisions, err := core.DecisionsFrom(recs)
	if err != nil {
		panic(err)
	}
	cfg.Replay = decisions
	sim := core.New(cfg)
	sim.Run()
	return sim
}
```

non si capisce nulla. Stai spiegando molto male.

- `trace.ReadJSONFile` reads a JSON Lines trace back: the list of its
  records. (After a run in the same program, `sim.Logger().Records()` gives
  the same list without a file.)
- `core.DecisionsFrom` extracts the decisions from the records.
- `SimConfig.Replay` makes the run take its decisions from there. The
  failure model and the Byzantine nodes of the configuration are ignored,
  and the delay model is not consulted.

The second part of `main` replays the saved trace with another seed, 999,
and no failure model at all:

```
replay: [{19 N0 deliver output more than once} {35 N1 deliver output more than once}], divergence ""
```

The same violations, at the same times: it is the recorded run.
`sim.Divergence()`, empty here, is the subject of the next section.

The decisions identify a message by its link and its position on the link —
the K-th message sent on N0→N1 — not by the order of the random draws. So a
replay stays the recorded run even if the code draws its random numbers in
another order, or uses another delay model: what matters is only that the
algorithm sends the same messages.

## When the replay diverges

Tutta la presentazione è contorta sotto.

Now the fix. A first attempt: keep `received` on stable storage, and send
the value again after a restart, as in lesson 6 — but forget to keep `value`
on stable storage too (`Remember: true`). Replaying the recorded run with it:

```
first fix: ended "stopped: divergence from the replayed run" at t=19
  message 2 on N0→N1 has payload FLOOD(<nil>), recorded FLOOD(hello)
```

The replay checks every message against the recorded one. At t=19 N0
restarts, and the fix makes it send the value again — but the value was
volatile, the crash erased it, and N0 sends `FLOOD(<nil>)`. The recorded run
sent `FLOOD(hello)` at that point. The two runs part there, and the replay
stops: from then on, there is no recorded run to follow. `EndReason()` says
so, and `Divergence()` says where and why. The divergence has found a bug in
the fix, at the exact message where it shows.

The second attempt keeps `value` on stable storage too (`KeepValue: true`),
which is the fix of lesson 6:

```
second fix: ended "stopped: divergence from the replayed run" at t=28
  message 2 on N1→N0 has payload FLOOD(hello), recorded ACK
```

The replay now gets past t=19: N0 restarts, does not deliver again, and
sends `FLOOD(hello)`, as in the recorded run. It diverges at t=28, when N1
restarts: with the fix, N1 sends the value to N0 at once, where the recorded
N1 had nothing to send and later answered with an `ACK`. This divergence is
expected: the fix is meant to change what a restarted node does, and the
replay shows the first point where it does.

A replay can follow the recorded run up to the first point where the code
behaves differently, and not beyond. For what happens after a fix, go back
to seeds and tests:

```
second fix, seed 3: []
```

So the two tools work together: **replay** to reopen the very run that went
wrong — to look at it, add notes, check a hypothesis — and to see where a
change first makes a difference; **seeds and tests** to check that the
fixed algorithm is correct on many runs.

## What a replay does not record

A replay fixes the delays, the failures and the Byzantine nodes. Two kinds
of choices are still drawn from the seed: the messages lost by a loss model
(lesson 4), and the random choices of the adversary. To replay a run with
losses or with a random adversary, keep the same seed.

## Tests

`main_test.go` checks the three facts of this lesson on traces kept in
memory: `TestReplayIsTheSameRun`, that the replay with another seed and no
failure model has the same violations and the same outputs at every node;
`TestReplayFindsTheFirstDifference`, that the first fix diverges on a
`FLOOD(<nil>)`; `TestFix`, that the second fix has no violation, and that
every correct node delivers, on 50 seeds.

## Exercises

1. Add an `n.Note` to `OnStart` and replay the saved trace. Does it
   diverge? Why not?
2. Replay the trace with `Delay: &core.FixedDelay{Min: 1, Max: 1}`. What
   happens, and why?
3. Make the first fix send nothing after a restart (keep only `received`
   stable). Where does the replay diverge now?
4. Run the second fix on 200 seeds, checking validity under crashes as well
   as no duplication. Do you find a failing seed?

Next: [11. A campaign](11-a-campaign.md) — measuring the three algorithms
under failures.
