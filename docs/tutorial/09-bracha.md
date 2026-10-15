# 9. Bracha

Lesson 8 showed why flooding cannot survive a liar node: a node delivers the
first value it receives, from whoever sends it. The fix is not to trust a
single node, but to deliver a value only when **enough nodes vouch for it**
— enough that the liars alone cannot make up the number. This is the idea of
**Bracha's reliable broadcast** (G. Bracha, *Asynchronous Byzantine
Agreement Protocols*, 1987), the standard broadcast algorithm for Byzantine
nodes. In this lesson you implement it, and run it against the attacks of
lesson 8.

The problem: n nodes, all connected to each other (a full mesh); at most F of
them are Byzantine; one node, the initiator, broadcasts a value. The
algorithm guarantees the properties of lesson 8 — validity, integrity,
consistency, no duplication — and one more:

- **totality**: if a correct node delivers, every correct node delivers.

It works if and only if **n > 3F**: fewer than a third of the nodes may be
Byzantine. With n = 7, as in this lesson, it tolerates F = 2.

The code is in
[`examples/tutorial/lesson09/`](../../examples/tutorial/lesson09). The same
algorithm, with crash recovery and more checks, is
[`examples/broadcast/bracha`](../../examples/broadcast/bracha).

## The strategy

The algorithm has three rounds of messages, and every node sends each kind
at most once:

1. **SEND**: the initiator sends its value v to every node.
2. **ECHO**: a node that receives the initiator's SEND sends ECHO(v) to
   every node: "the initiator sent me v".
3. **READY**: a node that has received ECHO(v) from more than (n+F)/2
   nodes, or READY(v) from F+1 nodes, sends READY(v) to every node: "enough
   nodes vouch for v".
4. **DELIVER**: a node that has received READY(v) from 2F+1 nodes delivers v.

With n = 7 and F = 2, the thresholds are: 5 ECHOs (more than 4.5), or 3
READYs, to send READY; 5 READYs to deliver. Each node counts its own
messages too.

The cost is one SEND to each of the n − 1 other nodes, and one ECHO and one
READY from each node to each other: (n − 1)(2n + 1) messages, O(n²). Naive
flooding on the same full mesh sends (n − 1)² messages: Bracha costs about
twice as much, and takes three message delays instead of one.

## Why the thresholds

Spiega meglio la frase sotto:

Each threshold is chosen so that the F Byzantine nodes cannot reach it on
their own, or make two values reach it.

**More than (n+F)/2 ECHOs.** Two sets of more than (n+F)/2 nodes, out of n,
have more than F nodes in common. So two different values cannot both
gather that many ECHOs: some node in common would be correct — there are
only F Byzantine — and a correct node echoes only one value. All the
correct nodes that send READY after enough ECHOs send it for the same value.

**F+1 READYs to send READY.** Among F+1 nodes at least one is correct, so
some correct node has already seen enough ECHOs for v: it is safe to join
it. This rule spreads READY to every correct node.

**2F+1 READYs to deliver.** Among 2F+1 nodes at least F+1 are correct. Their
READYs reach every correct node, which then sends READY by the second rule;
so every correct node sends READY(v), and every correct node eventually
receives at least n − F ≥ 2F+1 of them, and delivers. This is totality.

**n > 3F.** For validity the correct nodes alone must reach the thresholds,
since the Byzantine ones may stay silent: n − F ECHOs must be more than
(n+F)/2, and n − F READYs at least 2F+1. Both hold exactly when n > 3F. No
algorithm can do better: with n ≤ 3F, broadcast with Byzantine nodes is
impossible (Lamport, Shostak and Pease, 1982).

## Messages and state

Qui ci vuole una frase che dice che ora si inizia a implementare il protocollo.

The three kinds of messages are rendered as three Go structs. The value carried by each of them is a string, to keep the code simple:

```go
type (
	Send  struct{ Value string }
	Echo  struct{ Value string }
	Ready struct{ Value string }
)
```

A node must remember what it has done, so as never to do it twice — also
across a crash — and count the votes it has received:

```go
var (
	echoed    = core.NewStableVar[bool]("echoed")
	readySent = core.NewStableVar[bool]("readySent")
	delivered = core.NewStableVar[bool]("delivered")

	echoes  = core.NewVarWith("echoes", newVotes)
	readies = core.NewVarWith("readies", newVotes)
)
```

spiega anche le prime 3 variabili.

`echoes` and `readies` have type `votes`, a map from each value to the set
of nodes that sent it: `echoes.Get(n)["hello"]` is the set of nodes that
sent ECHO(hello) to n, and its size, `len(...)`, is the count of votes. A
set counts each node once, however many messages it sends: a liar cannot
vote twice.

The configuration has the initiator, the value, and F:

```go
type Bracha struct {
	Initiator core.NodeID
	Value     string
	F         int
}
```

The number of nodes n is not in the configuration: on a full mesh, a node's
neighbours are all the other nodes, so n is `len(n.Neighbors()) + 1`.
`OnStart` checks n > 3F, and stops the run with a `panic` if it does not
hold: an algorithm configured beyond its guarantees should not run at all.

## The handlers

aggiungi un cappello di introduzione.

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
spiega meglio il codice 

- A SEND counts only if it comes from the initiator — `m.From` is genuine,
  since channels are authenticated (lesson 8) — and only the first one: a
  Byzantine initiator that sends two SENDs gets one ECHO.
- An ECHO or a READY is a vote: `vote` adds the sender to the set of the
  value, and `check` applies the rules.

where check is defined as

```go
func (a *Bracha) check(n *core.Node, v string) {
	size := len(n.Neighbors()) + 1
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
spiega meglio il codice

The READY rule is written `2*echoes > size+F` rather than `echoes > (size+F)/2`
to avoid a division: in Go, `9/2` is `4`, and the threshold would be wrong.
When a node sends READY it counts its own vote, which may complete its 2F+1.
`echo`, called by the initiator in `OnStart` and by a node on the
initiator's SEND, sends ECHO to every node and counts its own.

## Run it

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

spiega meglio cosa si vuole ottenere


`outcome`, in `main.go`, counts how many correct nodes delivered each value.

- **No faults**: the seven nodes deliver `hello`, with 6 · 15 = 90
  messages.
- **Two liars**: N5 and N6 run the liar of lesson 8, adapted to the three
  messages: every value they send becomes `evil`. The five correct nodes
  deliver `hello`. `evil` gets at most 2 ECHOs and 2 READYs, the liars' own:
  far from 5.

The last three lines use a stronger adversary. The liars of lesson 8 lie at
random, each on its own. 

che vuol dire "lie at random"?

`adversary.SplitBrain` coordinates them: it splits
the correct nodes into two halves, once, and every Byzantine node tells one
half `hello` and the other `evil`. It is the worst case for consistency.

```go
func splitBrain() core.Adversary {
	return &adversary.SplitBrain{Lie: func(p any, group int) any {
		return lie(p, []string{"hello", "evil"}[group])
	}}
}
```

`Lie` is a function that SplitBrain calls on every message of a Byzantine
node, with the group of the receiver (0 or 1); `lie`, in `main.go`, returns
the message with another value.

cosa sono queste coalition? dove le hai introdotte?

- **Coalition N5, N6** (F nodes, correct initiator): every correct node
  delivers `hello`, in every run.
- **Coalition N0, N6** (F nodes, Byzantine initiator): the initiator itself
  sends `hello` to one half and `evil` to the other. In every run the
  correct nodes agree: they all deliver the same value. Validity and
  integrity promise nothing with a Byzantine initiator, but consistency and
  totality hold.
- **Coalition N0, N5, N6** (F+1 nodes): the correct nodes split in every
  run. With three Byzantine nodes, a half of the correct nodes plus the
  coalition reaches the thresholds for each value. The algorithm is not
  wrong: it was configured for F = 2, and the run has three liars.

`SplitBrain` is a *global* adversary: it coordinates all its nodes, and
watches the whole run. It runs only in the sequential engine (the default).

## Tests

`main_test.go` checks:

- `TestNoFaults`: every node delivers, with exactly (n − 1)(2n + 1)
  messages, on 20 seeds;
- `TestLiars`: with two liars, every correct node delivers `hello`, on 100
  seeds;
- `TestByzantineInitiator`: with the coalition N0, N6, the correct nodes
  never disagree, on 100 seeds;
- `TestCoalitionTooLarge`: with three, they do, in some runs;
- `TestResilienceCheck`: six nodes with F = 2 do not start.

## What Bracha assumes

perché le assunzioni di Bracha arrivano alla fine della lezione e non all'inizio?

- **A full mesh**: every node talks to every other. On other topologies the
  votes do not reach everybody.
- **Authenticated channels**: the standard threat model of lesson 8. With
  `ThreatModel{Forge: true}` one liar could send ECHOs in the name of every
  node, and fill any quorum alone.
- **Reliable channels**: Bracha does not retransmit. A lost ECHO or READY
  is a missing vote, and a node may never reach its threshold; a node down
  while the votes go by may never deliver, and counts as faulty for
  totality. On a lossy network Bracha needs the retransmissions of lesson 5
  underneath.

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
