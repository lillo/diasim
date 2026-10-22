# 5. Failures and the adversary

Benign failures (crashes, link failures, losses) and Byzantine behaviour are
both outside the algorithm: the same algorithm code runs under all of them.
They differ in who decides. Benign failures are decided by models before or
during the commit; Byzantine behaviour is decided by one `Adversary` that
sees the whole run.

## Failure models

A `FailureModel` (`failures.go`) returns the outages of a run: periods in
which a node is crashed or a directed link has failed. The simulator calls
it **once, in `New`**, with the nodes, the topology and the `failures`
stream. `Schedule` is a fixed list of outages; `FailureConfig` draws them;
`pkg/faults` has helpers that build schedules.

`scheduleOutages` merges overlapping or touching outages of the same node or
link (`mergeOutages`), so that each goes down and comes back once per
period, and queues a crash and a recovery event for each. Every scheduled
failure is also recorded in the trace as a `SCHEDULE` record: it is a
decision of the run, which replay reads back
([chapter 6](06-trace-replay.md)).

Failure events are the simulator's own events: at the same time they come
before every message and timer ([chapter 2](02-engine.md#the-canonical-order)).

Losses are different: a `LossModel` decides per message, at commit, drawing
from the sender's `loss` stream (`pkg/network` has `Bernoulli`).

## Byzantine nodes

`ByzantineConfig` chooses the initial coalition — `FixedByzantineNodes`, or
a fraction drawn from the `byzantine` stream — and names the adversary. A
Byzantine node is marked `byzantine` on its `Node`; the mark survives
crashes. The adversary may corrupt more nodes during the run, within its
`Budget`.

## The adversary's runtime

`Adversary` (`adversary.go`) has four hooks; `advRuntime`
(`adversary_runtime.go`) calls them and is the object the adversary receives
as its `View`/`Control`:

```
            ┌──────────────── Simulator ────────────────┐
  Start ◄───┤ before the first event                    │
            │                                           │
  OnEvent ◄─┤ handlers.run: an event of a puppet        │  Puppet: Honest, Perform,
            │   (start, delivery, tick) goes to the     │  Send, Broadcast, State
            │   adversary instead of the algorithm      │
            │                                           │
  OnSend ◄──┤ committer.applyActions: every message,    │  InFlight → Fate
            │   when it is sent, before delivery        │  (drop, delay, redirect,
            │   ("rushing")                             │   replace, copies)
            │                                           │
  OnInstant◄┤ main loop: after every instant            │  Control: Corrupt, Release,
            └───────────────────────────────────────────┘  Crash, Slow, Inject, Redeliver
```

- **Puppets.** For an event of a corrupted node, `handlers.run` builds a
  `Puppet` and calls `OnEvent`. The puppet acts through the same action
  buffer as an algorithm. `Puppet.Honest` runs the correct algorithm on the
  event without committing its actions (it records them in a temporary
  buffer and returns a copy), so a strategy can start from what an honest
  node would do and change it. A puppet's sends are recorded as
  `BYZ_SEND`.
- **Messages in flight.** `onSend` gives every message to `OnSend` and turns
  the returned `Fate` into deliveries. A puppet's messages are the
  adversary's own: anything goes. For a correct node's messages, each part
  of the fate is checked against the `ThreatModel` (`Drop`, `Tamper`,
  `Replay`; `Opaque` hides the payload; `Forge` governs `Inject` with a
  correct sender) and against the budget of links; what is not allowed is
  refused, recorded as `ADV_REFUSED`, and the message goes through
  unchanged. Allowed changes are recorded as `ADV_FATE`.
- **Actions.** `Control`'s actions (`Corrupt`, `Release`, `Crash`, `Slow`,
  `Inject`, `Redeliver`) return an error when refused, and the refusal is in
  the trace. The adversary can call them from any hook, but a node never
  changes status in the middle of an instant: `Corrupt`, `Crash` and
  `Release` called during an instant (from `OnSend` or `OnEvent`) are
  checked at once and take effect when the instant closes, in the order
  they were called, just before `OnInstant`; called from `Start` or
  `OnInstant` they take effect at once. A corruption with `Budget.Delay`
  becomes effective later, through an `evCorrupt` event. `Inject`,
  `Redeliver` and `Slow` act only on the future, and take effect at once.
  A runtime that acted at once from inside a commit made the commit of one
  node run the restart of another, and let the adversary see the time of
  the previous instant.
- **Knowledge.** With `Knowledge: Full` the adversary can inspect every
  node; with `Observed` only its puppets, and `Knowledge()` returns the
  payloads it has seen (learned in `onSend` and from its puppets'
  deliveries, recorded as `ADV_LEARN`).

The runtime draws from its own stream (`adversary.global`), and each puppet
from its own (`adversary`), so a strategy's randomness does not perturb the
rest of the run.

**Not replayed:** the adversary's choices are not in the decision record, so
a replay of a run with an adversary would be another execution: `Validate`
refuses it (roadmap item REP1 will record them).

## Where new behaviour goes

| New behaviour | Where |
|---|---|
| a new way of choosing crash schedules | a `FailureModel` (or a helper in `pkg/faults`) |
| a new channel behaviour per message (loss, …) | a `LossModel` in `pkg/network` |
| a coordinated attack | an `Adversary` in `pkg/adversary`, built from its building blocks |
| a new power of the attacker on correct nodes' messages | a field of `ThreatModel` and its check in `onSend` — a core change |
| a new action between instants | a method of `Control`, checked against threat model and budget, recorded in the trace — a core change |
