# 2. The engine

The engine is a sequential discrete-event simulator: one clock, one priority
queue of events, one event processed at a time. Its code is in
`pkg/core/event.go` (events and queue), `sequential.go` (the main loop) and
`commit.go` (the two phases of a node event).

## Events

An `event` has a time, a kind (`eventType`), the node it happens to, and the
fields that place it in the canonical order. The kinds:

| Kind | Scheduled by | Effect |
|---|---|---|
| `evStart` | the simulator, at time 0, one per node | `OnStart` |
| `evMessage` | the commit of a send | `OnMessage` on the receiver |
| `evTick` | the commit of a timer | `OnTick` |
| `evCrash`, `evNodeRecover` | the failure model, before the run | the node crashes; it restarts cleanly |
| `evLinkFail`, `evLinkRecover` | the failure model | a directed link fails or works again |
| `evMark` | `SimConfig.Marks` | a phase marker in the trace |
| `evCorrupt` | the adversary | a delayed corruption becomes effective |

An event is kept small — a run with a million nodes has millions of events
in flight ([chapter 8](08-performance.md)). The fields only some kinds need
(timer name and generation, restart count, link ends, mark label) are in a
separate `eventExtra`, nil for the others; a message event and its `Message`
are allocated together (`messageEvent`, `newMessageEvent`).

## The canonical order

Simultaneous events are processed in an order that depends only on the run:

1. events the simulator scheduled itself (starts, failures, recoveries,
   marks), in the order it created them;
2. then events created by nodes (messages, timers), ordered by
   - the time of the commit that created them (`CreatedAt`),
   - then the creating node (`Origin`, in ID order, which is the order of
     `SimConfig.Nodes`),
   - then the order in which that node created them (`SeqNum`, a per-node
     counter).

The simulator's own events get `CreatedAt = -1` and `Origin = NoNode`, so
they sort first; their `SeqNum` is a global counter (`Simulator.pushEvent`).
Node-created events get theirs in `committer.applyActions` (the `created`
closure).

The order is total, so the heap never has to break ties arbitrarily.
Because it is defined on the run (who created what, when) rather than on the
engine (insertion order into a data structure), it would be the same for any
correct engine, and each node sees the same sequence of events in every run.

**If you add a kind of event**, decide where it falls in this order and set
the three fields accordingly; never rely on the order in which events happen
to be pushed.

## The queue

`eventQueue` is a binary heap from `container/heap`. Each entry (`queued`)
holds the ordering key **by value** next to the pointer to the event, so
that comparisons read only the queue's contiguous memory, not events
scattered in the heap. `Push` appends and calls `heap.Fix` on the last
element; `Pop` moves the last element to the top and calls `heap.Fix` on it.
This is what `heap.Push` and `heap.Pop` do, without passing entries through
an `any` (which would allocate each one). The `Push`/`Pop` methods of
`heap.Interface` exist only to satisfy the interface.

## The main loop

`Simulator.runSequential` (`sequential.go`):

```
loop:
    if an instant just closed (the next event is later, or none is left):
        the status changes the adversary decided during it take effect
        adversary.OnInstant
        evaluate StopOnRequest / StopWhen → maybe stop
    if no event is left                   → end
    if the next event is beyond MaxTime  → end ("max time")
    if the replay has diverged            → stop
    if a new instant opens: the clock is set to its time
    take up to BatchSize events with the same time
    (an event that changes a node's status is a batch of its own):
        compute each one        (handlers run, actions are recorded)
    commit each one, in order   (actions are carried out, events scheduled)
```

An **instant** is the set of events with the same time. The clock is set
when an instant opens, so that everything that happens in it — handlers,
the adversary's hooks, the records of the trace — sees its time. The
adversary's `OnInstant` and the stop conditions run between instants, never
in the middle of one, also after the last instant before the horizon. No
node changes status (crashed, recovered, corrupted, released) in the middle
of an instant either: the failure model's crashes and recoveries are events
of their own, and the changes the adversary decides during an instant take
effect when it closes ([chapter 5](05-failures-adversary.md)).

A **batch** is a group of simultaneous events whose handlers all run before
any of their effects is committed. `BatchSize` defaults to 1, and it does
not change the execution: no event created by a commit can be due in the
same instant (delays and timers are at least 1), so the handlers of an
instant see the same node states whether earlier events of the instant are
committed before or after them. The one kind of commit that would change
what a later handler sees is a change of a node's status, so an event that
crashes, recovers or corrupts a node is a batch of its own
(`changesStatus`). A property test checks that BatchSize 1 and 8 give the
same execution, with failures and with an adversary.

## Compute

`Simulator.compute` turns an event into a `computeResult`. Failure events
become side effects (applied at commit); node events go to
`handlers.run` (`commit.go`), which:

1. numbers the event in the node's own sequence (`nextEvent`: the `Event`
   field of every record it causes);
2. **discards** it if the node is crashed, if it is a timer set before the
   node's last restart (`restartCount` differs), or if the timer was
   stopped or reset since (`timerDue` compares generations,
   [chapter 3](03-nodes-state-outputs.md#timers));
3. points the node at the action buffer (`n.runtime`), sets `n.now` and,
   for a timer, `n.fired`;
4. runs the handler: the algorithm's `OnStart`/`OnMessage`/`OnTick`, or,
   if the node is a puppet, the adversary's `OnEvent`
   ([chapter 5](05-failures-adversary.md));
5. for a periodic timer that fired and was not stopped, appends the action
   that arms it again (`rearm`);
6. returns the actions the handler recorded.

The handler sees only its node. `Node.Send`, `Broadcast`, timers,
`Output.Emit`, `Note` and `RequestStop` do nothing but append an `Action` to
the buffer.

### The action buffer

The handlers of a batch append to one buffer owned by `handlers` (`buf`),
emptied before each batch (`newBatch`). Each handler's actions are the part
of the buffer it filled, returned as a slice with its capacity capped
(`recorded`), so that a later handler's appends never write over it: if the
buffer grows, the earlier slices keep the old array. The actions of a
handler are therefore valid **until the commit of its batch**; nothing may
keep them longer. (The trace copies what it needs; `Puppet.Honest` returns a
copy.)

## Commit

`Simulator.commitResult` applies side effects (crash flags, the set of
failed links, marks, corruptions), and for a node event calls
`committer.commitNodeEvent`, which records the event (start, delivery,
timer fired — or why it was dropped or discarded) and carries out the
actions in `applyActions`.

### The path of a message

For each `ActionSend` of node `from` to `to`, at time `t`:

```
 n.sent++  → message ID  MsgID{From, Seq}
 record MSG_SEND
 not a neighbour (TopologyReader.HasEdge)?   → MSG_DROP "not a neighbor"
 link failed?                                → MSG_DROP "link failed"
 LossModel says lost (sender's loss stream)? → MSG_DROP "lost"
 k = position of the message on from→to (n.linkSent)
 delay = replay ? recorded delay of (from, to, k)
       : RandomDelay ? drawn from the sender's delay stream
       : DelayModel.Delay
 delay = max(delay, 1)
 adversary present?  → its OnSend decides the deliveries (none, one, copies,
                       redirected, replaced, delayed), within the threat
                       model and budget
 schedule each delivery as a message event at t + delay
 record MSG_SCHED (with k and the delivery time: the decision record)
```

A message to a node that has crashed by delivery time is dropped when its
event is processed (`node crashed`), not when it is sent: the sender cannot
know.

The other actions: outputs are recorded and checked against their semantics
(`commitOutput`), notes and stop requests are recorded, and a timer becomes
an `evTick` event with its name, generation and the node's restart count.

## Ending a run

The run ends when the queue is empty (`EndReason` ""), when the next event
is after `MaxTime` ("max time"), or when a stop condition holds after an
instant ("stopped: …", also for a replay that diverged). `Run` returns the
number of events processed.
