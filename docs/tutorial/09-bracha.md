# 9. Bracha

Lesson 8 showed why flooding cannot survive a liar: a node delivers the
first value it receives, from whoever sends it. The fix is not to trust a
single node, but to deliver a value only when **enough nodes vouch for it**
— so many that the liars alone cannot make up the number. This is the idea
of **Bracha's reliable broadcast** (G. Bracha, *Asynchronous Byzantine
Agreement Protocols*, 1987), the standard broadcast algorithm with Byzantine
nodes. In this lesson you implement it, and run it against the attacks of
lesson 8.

The code is in
[`examples/tutorial/lesson09/`](../../examples/tutorial/lesson09). The same
algorithm, with crash recovery and more checks, is
[`examples/broadcast/bracha`](../../examples/broadcast/bracha).

## The problem and its assumptions

The setting is the following:

- **n nodes, all connected to each other** (a full mesh): every node can
  send a message to every other. On other topologies the votes would not
  reach everybody.
- **At most F of them are Byzantine**, and the algorithm knows F.
- **n > 3F**: fewer than a third of the nodes are Byzantine. With n = 7, as
  in this lesson, F can be 2. The reason for this bound is explained below,
  with the thresholds.
- **Authenticated channels**: the standard threat model of lesson 8. A
  message that says it comes from N0 really comes from N0. Without this, one
  liar could send messages in the name of every node, and vote as many
  times as it likes.
- **Reliable channels**: no message is lost, and no node crashes while the
  votes go by. Bracha does not retransmit: a lost message is a missing vote.
  On a lossy network, the retransmissions of lesson 5 are needed underneath.

One node, the initiator, broadcasts a value. The algorithm guarantees the
properties of lesson 8 — validity, integrity, consistency, no duplication —
and one more:

- **totality**: if a correct node delivers, every correct node delivers.

## The strategy

The algorithm has three rounds of messages, and every node sends each kind
of message at most once:

1. **SEND**: the initiator sends its value v to every node.
2. **ECHO**: a node that receives the initiator's SEND sends ECHO(v) to
   every node. An ECHO means: "the initiator sent me v".
3. **READY**: a node that has received ECHO(v) from more than (n+F)/2 nodes,
   or READY(v) from F+1 nodes, sends READY(v) to every node. A READY means:
   "enough nodes vouch for v, and I am ready to deliver it".
4. **DELIVER**: a node that has received READY(v) from 2F+1 nodes delivers
   v.

Each ECHO and each READY is a **vote** for a value, and a node counts the
votes it receives, its own included. With n = 7 and F = 2, the thresholds
are: 5 ECHOs (more than 4.5) or 3 READYs to send READY; 5 READYs to
deliver.

## Why these thresholds

A threshold is a number of votes for the same value. The F Byzantine nodes
can always add up to F votes of their own, for any value, even for two
different values at the same time. So each threshold is chosen with two
goals:

- the Byzantine nodes must not reach it *alone*: among the votes that reach
  it, some must come from correct nodes, which vote only for what they
  really saw;
- two *different* values must not both reach it: otherwise two correct
  nodes could act on two different values.

Each threshold of Bracha achieves exactly what its step needs.

**More than (n+F)/2 ECHOs, to send READY.** Take two sets of more than
(n+F)/2 nodes each, out of n. Together they count more than n + F nodes, so
they have more than F nodes in common. At least one of the common nodes is
correct, since there are only F Byzantine ones. A correct node echoes only
one value. So two different values can never both gather that many ECHOs:
all the correct nodes that send READY because of the ECHOs send it for the
same value.

**F+1 READYs, to send READY.** Among F+1 nodes at least one is correct, and
a correct node sends READY(v) only for good reasons. So a node that sees F+1
READY(v) can safely join them. This rule spreads READY to every correct
node, also to those that missed some ECHOs.

**2F+1 READYs, to deliver.** Among 2F+1 nodes at least F+1 are correct.
Their READYs reach every correct node, which then sends READY by the
previous rule. So every correct node sends READY(v), every correct node
eventually receives at least n − F ≥ 2F+1 of them, and delivers. This is
totality.

**n > 3F.** The Byzantine nodes may stay silent, so the correct nodes alone
must be able to reach the thresholds, or nobody would ever deliver: n − F
ECHOs must be more than (n+F)/2, and n − F READYs at least 2F+1. Both hold
exactly when n > 3F. No algorithm can do better: with n ≤ 3F, broadcast with
Byzantine nodes is impossible (Lamport, Shostak and Pease, 1982).

## The cost

There is one SEND to each of the n − 1 other nodes, and one ECHO and one
READY from each node to each other: (n − 1)(2n + 1) messages, O(n²). Naive
flooding on the same full mesh sends (n − 1)² messages: Bracha costs about
twice as much, and takes three message delays instead of one.

## The implementation

We now implement the algorithm in DIASIM: the messages, the state of a
node, the configuration, and the handlers.

### Messages

The three kinds of messages are three Go structs. The value they carry is a
string, to keep the code simple:

```go
type (
	Send  struct{ Value string }
	Echo  struct{ Value string }
	Ready struct{ Value string }
)
```

### State

A node must remember what it has done, so as never to do it twice, and
count the votes it has received:

```go
var (
	echoed    = core.NewStableVar[bool]("echoed")
	readySent = core.NewStableVar[bool]("readySent")
	delivered = core.NewStableVar[bool]("delivered")

	echoes  = core.NewVarWith("echoes", newVotes)
	readies = core.NewVarWith("readies", newVotes)
)
```

- `echoed` is true once the node has sent its ECHO; it echoes only once,
  whatever it receives later.
- `readySent` is true once the node has sent its READY; it sends READY only
  once.
- `delivered` is true once the node has delivered; it delivers only once.

These three are stable variables (lesson 6): a node that crashes and
restarts must not echo, send READY or deliver a second time — possibly for
another value.

- `echoes` and `readies` count the votes. Their type is `votes`, a map from
  each value to the set of nodes that sent it: `echoes.Get(n)["hello"]` is
  the set of nodes that sent ECHO(hello) to n, and its size,
  `len(echoes.Get(n)["hello"])`, is the number of votes for `hello`. A set
  counts each node once, however many messages it sends: a liar cannot vote
  twice for the same value.

### Configuration

The configuration has the initiator, the value, and F:

```go
type Bracha struct {
	Initiator core.NodeID
	Value     string
	F         int
}
```

The number of nodes n is not in the configuration: on a full mesh, a node's
neighbours are all the other nodes, so n is `n.Degree() + 1` (`n.Degree()`
is the number of a node's neighbours).

### Handlers

Each step of the strategy becomes a piece of code. `OnStart` performs the
first step, SEND, on the initiator. `OnMessage` receives the three kinds of
messages and applies the other steps. Bracha has no timers, so `OnTick` does
nothing. Three helpers keep the handlers short: `echo` sends an ECHO,
`vote` records a vote, `check` applies the READY and DELIVER rules.

```go
func (a *Bracha) OnStart(n *core.Node) {
	if size := n.Degree() + 1; size <= 3*a.F {
		panic(fmt.Sprintf("bracha: %d nodes cannot tolerate F = %d: n > 3F is required", size, a.F))
	}
	if n.ID() == a.Initiator && !echoed.Get(n) {
		n.Broadcast(Send{Value: a.Value})
		a.echo(n, a.Value)
	}
}
```

`OnStart` first checks n > 3F, and stops the run with a `panic` if it does
not hold: an algorithm configured beyond its guarantees should not run at
all. Then the initiator sends its value to every node, and echoes it itself,
as every node does on receiving the SEND.

```go
func (a *Bracha) echo(n *core.Node, v string) {
	echoed.Set(n, true)
	n.Broadcast(Echo{Value: v})
	vote(echoes.Get(n), v, n.ID())
	a.check(n, v)
}

func vote(vs votes, v string, from core.NodeID) {
	if vs[v] == nil {
		vs[v] = map[core.NodeID]bool{}
	}
	vs[v][from] = true
}
```

`echo` records that the node has echoed, sends ECHO(v) to every node,
counts its own vote, and checks the rules: its own ECHO may be the one that
completes a threshold. `vote` adds the sender to the set of the value,
creating the set the first time the value is seen.

```go
func (a *Bracha) OnMessage(n *core.Node, m core.Message) {
	switch msg := m.Payload.(type) {
	case Send:
		if m.From == a.Initiator && !echoed.Get(n) {
			a.echo(n, msg.Value)
		}
	case Echo:
		vote(echoes.Get(n), msg.Value, m.From)
		a.check(n, msg.Value)
	case Ready:
		vote(readies.Get(n), msg.Value, m.From)
		a.check(n, msg.Value)
	}
}
```

`OnMessage` tells the three kinds of messages apart with a type switch
(lesson 5):

- **SEND**: the node echoes the value, but only if the message comes from
  the initiator — `m.From` is genuine, since channels are authenticated —
  and only the first time: a Byzantine initiator that sends two SENDs with
  two values gets one ECHO from each correct node.
- **ECHO** and **READY**: the message is a vote. The node records it, in
  `echoes` or `readies`, and checks the rules for that value.

```go
func (a *Bracha) check(n *core.Node, v string) {
	size := n.Degree() + 1
	if !readySent.Get(n) && (2*len(echoes.Get(n)[v]) > size+a.F || len(readies.Get(n)[v]) >= a.F+1) {
		readySent.Set(n, true)
		n.Broadcast(Ready{Value: v})
		vote(readies.Get(n), v, n.ID())
	}
	if !delivered.Get(n) && len(readies.Get(n)[v]) >= 2*a.F+1 {
		delivered.Set(n, true)
		outputs.Deliver.Emit(n, v)
	}
}
```

`check` applies the two rules of the strategy, for value v:

- **READY rule** (first `if`): if the node has not sent READY yet, and it
  has more than (n+F)/2 ECHOs for v, or at least F+1 READYs for v, it
  records that it sent READY, sends READY(v) to every node, and counts its
  own vote. The condition on the ECHOs is written `2*echoes > size+F`
  rather than `echoes > (size+F)/2` to avoid a division: in Go, `9/2` is
  `4`, and the threshold would be wrong.
- **DELIVER rule** (second `if`): if the node has not delivered yet, and it
  has at least 2F+1 READYs for v, it delivers v. The node's own READY,
  counted just before, may be the one that completes the 2F+1.

## Running it against the attacks

We now check, by running it, what the theory promises. `main` runs four
experiments on seven nodes with F = 2:

1. **no faults**: every node must deliver, with (n − 1)(2n + 1) messages;
2. **two liars**, as in lesson 8: the correct nodes must deliver the
   initiator's value, and nothing else;
3. **a coordinated attack, within F**: two Byzantine nodes try to make the
   correct nodes disagree; they must not succeed, even when one of them is
   the initiator;
4. **the same attack, beyond F**: with three Byzantine nodes, the
   guarantees no longer hold, and the attack must succeed — the bound
   n > 3F is tight.

```bash
go run ./examples/tutorial/lesson09
```

```
no faults:             map[hello:7] 90 messages
two liars:             map[hello:5]
coalition [N5 N6]     :   0 runs out of 100 with correct nodes disagreeing,   0 with some delivering nothing
coalition [N0 N6]     :   0 runs out of 100 with correct nodes disagreeing,   0 with some delivering nothing
coalition [N0 N5 N6]  : 100 runs out of 100 with correct nodes disagreeing,   0 with some delivering nothing
```

The function `outcome`, in `main.go`, counts how many correct nodes
delivered each value.

### No faults, and two liars

Without faults the seven nodes deliver `hello`, with 6 · 15 = 90 messages.

With two liars, N5 and N6 run the liar of lesson 8, adapted to the three
kinds of messages: every value they send, in an ECHO or a READY, becomes
`evil`. The five correct nodes deliver `hello`. The value `evil` gets at
most 2 ECHOs and 2 READYs, the liars' own: far from the 5 needed.

### A coordinated attack

The liar of lesson 8 tells everybody the same lie: every message it sends
carries `evil`. That is easy to defeat, since all the correct nodes see the
same thing. A stronger attack tells *different* nodes *different* things,
and coordinates all the Byzantine nodes so that they tell the same node the
same thing. Recall from lesson 8 that a single adversary controls all the
Byzantine nodes of a run; the set of nodes it controls is called the
**coalition**.

`adversary.SplitBrain` is such an adversary. At the start, it splits the
correct nodes into two halves, at random. Then every node of the coalition
tells one half `hello` and the other half `evil`. It is the worst case for
consistency: each half is pushed towards a different value.

```go
func splitBrain() core.Adversary {
	return &adversary.SplitBrain{Lie: func(p any, group int) any {
		return lie(p, []string{"hello", "evil"}[group])
	}}
}
```

`Lie` is the function that `SplitBrain` calls on every message a coalition
node sends, with the half (0 or 1) of the receiver: it returns the message
to send instead. Here it puts `hello` in the messages to half 0, and `evil`
in those to half 1; `lie`, in `main.go`, returns a SEND, ECHO or READY with
the given value.

`main` runs this attack with three coalitions, on 100 seeds each, and
counts the runs where the correct nodes disagree:

- **N5 and N6** (F nodes, correct initiator): every correct node delivers
  `hello`, in every run. The coalition cannot even make `evil` reach the
  thresholds.
- **N0 and N6** (F nodes, Byzantine initiator): now the initiator itself
  sends `hello` to one half and `evil` to the other. Validity and
  integrity require nothing here, since the initiator is Byzantine (lesson
  8). But consistency and totality hold: in every run, the correct nodes
  all deliver the same value.
- **N0, N5 and N6** (F+1 nodes): the correct nodes disagree in every run.
  With three Byzantine votes, one half of the correct nodes plus the
  coalition reaches the thresholds for `hello`, and the other half plus the
  coalition for `evil`. The algorithm is not wrong: it was configured for
  F = 2, and the run has three Byzantine nodes.

`SplitBrain` is a *global* adversary: it coordinates all its nodes, and
watches the whole run. It runs only in the sequential engine (the default).

## Tests

`main_test.go` turns the four experiments into tests:

- `TestNoFaults`: every node delivers, with exactly (n − 1)(2n + 1)
  messages, on 20 seeds;
- `TestLiars`: with two liars, every correct node delivers `hello`, on 100
  seeds;
- `TestByzantineInitiator`: with the coalition N0, N6, the correct nodes
  never disagree, on 100 seeds;
- `TestCoalitionTooLarge`: with the coalition of three, they do, in some
  runs;
- `TestResilienceCheck`: six nodes with F = 2 do not start.

## Exercises

1. Run the coalition N0, N5, N6 with `F: 3` on 7 nodes. What happens, and
   why? Then with 10 nodes and `F: 3`.
2. Make N5 and N6 silent (`adversary.Silent{}`). Do the correct nodes
   deliver? Now make three nodes silent: what breaks, validity or
   consistency?
3. Lower the ECHO threshold to `2*echoes > size` (a simple majority), and
   run the coalition N0, N6 again. Which property breaks now? Explain it
   with the thresholds: how many ECHOs can each value get?
4. Add losses (`network.Bernoulli{P: 0.05}`) and count, on 100 seeds, the
   runs where a correct node does not deliver.

Next: [10. Replaying a run](10-replaying-a-run.md) — reopening a run that
went wrong.
