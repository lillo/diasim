# 10. Replaying a run

When a test over many seeds (lesson 3) finds a run that goes wrong, the
work starts. You look at that run to understand what happened, you change
the code, and you want to know whether the change fixes *that* run. For
this you need to execute the same run again, also after the code has
changed.

This lesson presents **replay**: the mechanism that executes a recorded run
again, exactly, taking every choice the simulator made from the trace of
that run. You will see why the seed alone is not enough, how to replay a
run, and what replay tells you when the code has changed.

The code is in
[`examples/tutorial/lesson10/`](../../examples/tutorial/lesson10). The
algorithm is the reliable flooding of lesson 5, with the two problems that
lesson 6 fixed: a restarted node forgets that it delivered, and forgets the
value. Two configuration fields, `Remember` and `KeepValue`, turn on the
fixes, so that we can try them on the run that goes wrong.

## The run that went wrong

`main` runs the flooding of lesson 5 on a ring of eight nodes, with a
quarter of the nodes crashing at random, and looks for the first seed with a
violation:

```go
func firstFailing(nodes core.Nodes) int64 {
	for seed := int64(1); seed <= 1000; seed++ {
		sim := core.New(config(nodes, seed))
		sim.Run()
		if len(sim.Violations()) > 0 {
			return seed
		}
	}
	panic("no run with a violation in the first 1000 seeds")
}
```

It finds seed 3, and runs it again saving its trace in
`results/lesson10.jsonl`, with the JSON Lines sink of lesson 2:

```go
f, err := os.Create("results/lesson10.jsonl")
...
jsonl := trace.NewJSONWriter(f)
cfg := config(nodes, seed)
cfg.Trace = []core.Sink{jsonl}
sim := core.New(cfg)
sim.Run()
if err := jsonl.Close(); err != nil {
	panic(err)
}
```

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

These are the two problems of lesson 5. N0 restarts at t=19 and delivers
again. N1, which crashed at t=10 and recovered at t=28, has forgotten the
value, and delivers it again when N0 retransmits it.

## Why the seed is not enough

Lesson 2 showed that the same configuration with the same seed gives the
same run. To see the limit of this, think of how the simulator makes its
random choices. The seed fixes sequences of random numbers, like decks of
cards shuffled in a given order: each node has its own deck for the delays
of its messages. Every time a node sends a message, the simulator takes the
next card from that node's deck to decide the delay.

As long as the code does not change, every message takes the same card, and
the run is the same. Now suppose a fix makes a node send one more message.
That message takes a card, and every later message of that node gets the
card that was meant for the one before it: from that point on its delays
change, the messages arrive in another order, and the other nodes react
differently. The
run is no longer the one that went wrong. If the bug disappears, you cannot
tell whether the fix fixed it, or whether the new run simply never reaches
the bad situation.

## Replay

Replay solves this by not drawing the choices at all. The trace of a run
records every choice the simulator made — they are called **decisions**:

- the delay of every message, identified by its link and its position on
  the link (the 1st message from N0 to N1, the 2nd, ...);
- the schedule of crashes and recoveries;
- the Byzantine nodes.

A replay executes the run again, taking each decision from the trace: the
1st message from N0 to N1 gets the delay that the 1st message from N0 to N1
had in the recorded run, whatever other messages were sent before it. So
the run stays the recorded one even if the code changes, as long as the
algorithm sends the same messages.

A replay takes three steps: read the trace, extract the decisions, and run
with them. `main.go` puts them in a function:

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

1. `trace.ReadJSONFile(path)` reads the saved trace: the list of its
   records. (If the run was made in the same program, `sim.Logger().Records()`
   gives the same list, without a file.)
2. `core.DecisionsFrom(recs)` extracts the decisions from the records.
3. `cfg.Replay = decisions` tells the simulator to take its decisions from
   there. The failure model and the Byzantine nodes of the configuration
   are ignored, and the delay model is not used.

## Replaying the run

The second part of `main` replays the saved trace, with a configuration
that would give a completely different run on its own: another seed, 999,
and no failure model at all.

```go
cfg = config(nodes, 999)
cfg.Failures = nil
again := replay(cfg, "results/lesson10.jsonl")
```

```
replay: [{19 N0 deliver output more than once} {35 N1 deliver output more than once}], divergence ""
```

The same violations, at the same times: it is the recorded run. The crashes
come from the trace, not from the configuration. `sim.Divergence()`, empty
here, is explained in the next section.

## Replaying with changed code

Now we change the code and replay the same run, to see what the change does
to it. During a replay the simulator compares every message the new code
sends with the message recorded at the same position on the same link. As
long as they are the same, the run follows the recorded one. When the new
code sends a different message, or sends one the recorded run did not
send, there is no recorded decision for it: the two runs have **diverged**.
The replay stops there, and reports where and why:

- `sim.EndReason()` is `"stopped: divergence from the replayed run"`;
- `sim.Divergence()` describes the first difference.

A divergence is not an error of the replay: it is the first point where
the changed code behaves differently from the old one. That is exactly
what you want to know about a fix.

**A first fix.** We keep `received` on stable storage and send the value
again after a restart, as in lesson 6 — but we forget to keep `value` on
stable storage too. This is the configuration `Remember: true`:

```
first fix: ended "stopped: divergence from the replayed run" at t=19
  message 2 on N0→N1 has payload FLOOD(<nil>), recorded FLOOD(hello)
```

At t=19 N0 restarts. With the fix it does not deliver again, and sends the
value to its neighbours again. But `value` was volatile: the crash erased
it, and N0 sends `FLOOD(<nil>)`. The recorded run sent `FLOOD(hello)` at
that point, so the runs diverge there. The divergence has found a bug in the
fix, at the exact message where it shows.

**The second fix** keeps `value` on stable storage too (`KeepValue: true`):
this is the fix of lesson 6.

```
second fix: ended "stopped: divergence from the replayed run" at t=28
  message 2 on N1→N0 has payload FLOOD(hello), recorded ACK
```

Now the replay gets past t=19: N0 restarts, does not deliver again, and
sends `FLOOD(hello)`, as in the recorded run. It diverges at t=28, when N1
restarts. With the fix, N1 remembers the value and sends it to N0 at once;
in the recorded run N1 had forgotten it, had nothing to send, and later
answered with an `ACK`. This divergence is expected: the fix is meant to
change what a restarted node does, and the replay shows where it first
does.

Beyond the divergence there is no recorded run to follow. To check what the
fixed algorithm does after that point, go back to seeds and tests:

```
second fix, seed 3: []
```

So the two tools work together. **Replay** reopens the very run that went
wrong, to look at it and to see where a change first makes a difference.
**Seeds and tests** check that the fixed algorithm is correct on many runs.

## What a replay does not record

A replay fixes the delays, the failures and the Byzantine nodes. Two kinds
of choices are still drawn from the seed: the messages lost by a loss model
(lesson 4), and the random choices of the adversary. To replay a run with
losses or with a random adversary, keep the same seed.

## Tests

`main_test.go` checks the three facts of this lesson, on traces kept in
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
