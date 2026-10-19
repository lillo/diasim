# 8. A Byzantine node

So far a node that failed did so by stopping: it crashed, and maybe
recovered. A node can also fail by **doing the wrong thing**: a bug, a
corrupted memory, a misconfiguration, or an attacker who has taken control
of it. Such a node keeps running, sends messages, and answers — but what it
says may be false. It is called **Byzantine**, after the Byzantine generals
of Lamport, Shostak and Pease (1982).

In this lesson you learn how DIASIM simulates Byzantine nodes, and you see
what one of them does to the reliable flooding of lesson 6. Nothing in the
algorithm changes: the problem is that flooding trusts every message it
receives, and a single liar is enough to break it.

The code is in
[`examples/tutorial/lesson08/`](../../examples/tutorial/lesson08): the
algorithm is the one of lesson 6; `main.go` adds a Byzantine node, in three
scenarios.

## What the algorithm should guarantee

With Byzantine nodes, the specification of broadcast speaks only of the
**correct** nodes, the ones that are not Byzantine: what a Byzantine node
delivers, or claims to deliver, means nothing. The usual properties are:

- **validity**: if the initiator is correct, every correct node delivers its
  value;
- **integrity**: if the initiator is correct, a correct node delivers only
  its value — nothing that the initiator did not send;
- **consistency**: no two correct nodes deliver different values — also
  when the initiator is Byzantine.

No duplication (lesson 3) is still required: a correct node delivers at
most once. Integrity and consistency are new. With crashes they held by
themselves: a crashed node says nothing, and so it says nothing false. With
Byzantine nodes they must be guaranteed by the algorithm.

## Byzantine nodes in DIASIM

A Byzantine node does not run the algorithm but is controlled by the
**adversary**, which decides what it does. The configuration says which
nodes are Byzantine and who the adversary is:

```go
cfg.Byzantine = &core.ByzantineConfig{
	FixedByzantineNodes: nodes.IDs("N3"),
	Adversary:           adversary.Intercept(liar{Value: "evil"}),
}
```

- `FixedByzantineNodes` lists the Byzantine nodes: here N3 (`nodes.IDs`
  turns a list of names into a list of identifiers).
  (`ByzantineNodeRate`, instead, draws a fraction of the nodes at random.)
- `Adversary` is the adversary that runs them, a value of type
  `core.Adversary`. Package `github.com/lillo/diasim/pkg/adversary` has ready-made ones, and
  the building blocks to write new ones.

There is a single adversary that controls all the Byzantine nodes of a run.
These nodes are its *puppets*, and it can coordinate them. In a trace, a
Byzantine node is marked at the start (`NODE_BYZANTINE`), and the messages
the adversary makes it send are recorded with the label `BYZ_SEND`.

After the run, `sim.IsByzantine(id)` says whether a node is Byzantine, and
`sim.IsCorrect(id)` whether it is up and not Byzantine.

## A liar

The simplest way to write an adversary is to let the Byzantine node run the
correct algorithm and change only the messages it sends. An
**interceptor** does exactly that: for each message the node would send, it
returns the messages actually sent — the same one, a changed one, several,
or none. A liar node changes the value in every `Msg`, and lets the `ACK`s
through:

```go
type liar struct {
	Value any
	To    []core.NodeID
}

func (l liar) InterceptSend(_ core.NodeID, a core.Action, _ []core.NodeID, _ *core.Rand) []core.Action {
	if _, ok := a.Payload().(Msg); ok && (len(l.To) == 0 || slices.Contains(l.To, a.To())) {
		a = a.WithPayload(Msg{Value: l.Value})
	}
	return []core.Action{a}
}
```

- `InterceptSend` is the method of the interface `adversary.Interceptor`.
  Its parameters are the sender, the send it is about to perform, the
  neighbours of the node and a random stream; the liar uses only the send.
- A send is a `core.Action`: `a.To()` is the receiver, `a.Payload()` the
  message, and `a.WithPayload(p)` returns the same send with another
  message.
- `To` restricts the lie to some receivers: with `To` empty the liar lies to
  everybody; with `To: nodes.IDs("N5")`, only to N5. `slices.Contains`,
  from Go's standard library, says whether a list contains an element.

`adversary.Intercept(liar{...})` turns the interceptor into an adversary:
each Byzantine node runs the algorithm correctly, and every message it sends
goes through the liar.

## Run it

```bash
go run ./examples/tutorial/lesson08
```

### A Byzantine relay

The first run is the line of six nodes, with unit delays, and N3 Byzantine.
The program prints its trace, then what each node delivered:

```
a Byzantine relay:
  N0  delivered [hello]
  N1  delivered [hello]
  N2  delivered [hello]
  N3  delivered [hello]  (Byzantine)
  N4  delivered [evil]
  N5  delivered [evil]
```

These are the lines of the trace that matter:

```
t=0    WARN  NODE_BYZANTINE N3         node marked as Byzantine
...
t=3    INFO  MSG_DELIVER    N3         from=N2 payload=FLOOD(hello)
t=3    WARN  BYZ_SEND       N3         to=N2 payload=ACK (adversary-controlled)
t=3    WARN  BYZ_SEND       N3         to=N4 payload=FLOOD(evil) (adversary-controlled)
t=4    INFO  MSG_DELIVER    N4         from=N3 payload=FLOOD(evil)
t=4    INFO  OUTPUT         N4         deliver=evil
```

N3 receives `hello`, acknowledges it honestly, and forwards `evil`. N4 has
no way to know: the message comes from its neighbour, as it should, and
carries a value. It delivers `evil`, and passes it on to N5. The initiator
is correct, and two correct nodes delivered a value it never sent:
**integrity** is broken. N3's own `OUTPUT` says `hello`, but it means
nothing because N3 is Byzantine.

### A Byzantine initiator

The second run is a ring, with N0 Byzantine: it sends `hello` to N1, and
`evil` to N5.

```
a Byzantine initiator:
  N0  delivered [hello]  (Byzantine)
  N1  delivered [hello]
  N2  delivered [hello]
  N3  delivered [hello]
  N4  delivered [evil]
  N5  delivered [evil]
```

The value travels around the ring in both directions, `hello` one way and
`evil` the other, and the correct nodes split: N1, N2 and N3 deliver
`hello`, N4 and N5 `evil`.

Which property is broken? Validity and integrity are stated *if the
initiator is correct*: they speak of "the initiator's value", and a
Byzantine initiator has no single value — it sent two. So with a Byzantine
initiator they require nothing. **Consistency** has no such condition: the
correct nodes must deliver the same value, whatever the initiator does. Here
they do not: consistency is broken.

### One liar, many paths

Could redundancy help, as it did with losses in lesson 4? The third part of
`main` puts the liar N3 in a full mesh of 12 nodes, with random delays, on
100 seeds:

```
one liar in a mesh of 12: 31 runs out of 100 with correct nodes fooled, 48 nodes in all
```

In a full mesh every node receives `hello` directly from N0. But it also
receives `evil` from N3, two hops away; when the direct message is slow and
the two hops are fast, the lie arrives first, and flooding delivers the
first value it sees. Redundancy does not help: more paths only give the
liar more chances, as long as a node trusts whatever arrives first.

## What the adversary can do

The liar changed the messages of its own node. Can an adversary also change
the messages of the correct nodes, or send a message pretending to be N0?
That is decided by the **threat model**, `SimConfig.Threat`, of type
`core.ThreatModel`. Its zero value — the one used so far — is the standard
model of Byzantine fault tolerance:

- the channels are **authenticated**: a message from N0 really comes from
  N0, and a Byzantine node cannot forge it;
- the channels have **integrity**: the adversary cannot change the messages
  of correct nodes in transit, nor deliver them twice;
- the adversary **can read** every message, and knows the state of every
  node.

So the adversary controls the Byzantine nodes completely, and the correct
ones not at all; it lies only through its own nodes. The fields of
`ThreatModel` give it more power — `Forge` to send messages in the name of
any node, `Tamper` to change messages in transit, `Drop` to lose them,
`Replay` to deliver them again — for algorithms designed for a weaker
network. Every algorithm in this tutorial assumes the standard model.

Package `adversary` also has ready-made interceptors and adversaries:
`adversary.Silent{}` drops every message of its nodes (they look crashed,
but keep receiving), `Corrupting` and `Equivocating` replace the messages
with a fixed value, always or at random, and more elaborate ones coordinate
several Byzantine nodes.

## Tests

`main_test.go` checks the first two runs — `TestByzantineRelay`, that N4
and N5 are fooled; `TestByzantineInitiator`, that the correct nodes deliver
two different values — and one more: `TestSilentLooksCrashed`, with a
`Silent` N3 on a ring. Its neighbours never get its `ACK` and retransmit to
it forever, as to a node crashed permanently: the run needs the horizon of
lesson 7. The value goes round the ring the other way, and every correct
node delivers it.

## Exercises

1. In the mesh, make two nodes Byzantine, then three. How many correct
   nodes are fooled, on the 100 seeds?
2. Replace the liar with `adversary.Equivocating{CorruptedValue: Msg{Value:
   "evil"}, CorruptFraction: 0.5}`. It also replaces the `ACK`s: what
   happens to the run, and why? Bound it with `MaxTime`.
3. Write an interceptor that lets the value through but drops the `ACK`s.
   Which property breaks, if any? What happens to the run?
4. Change the algorithm: a node delivers a value only when it has received
   it from two different neighbours. Does it stop one liar in the full mesh?
   And on a ring? What does it cost?

Next: [9. Bracha](09-bracha.md) — tolerating F liars out of n > 3F.
