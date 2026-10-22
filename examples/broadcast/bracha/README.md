# Bracha's reliable broadcast

## Algorithm

One broadcaster, n processes, up to F of them Byzantine, n > 3F
(G. Bracha, *Asynchronous Byzantine Agreement Protocols*, Information and
Computation 75(2), 1987; Cachin, Guerraoui, Rodrigues, *Introduction to
Reliable and Secure Distributed Programming*, 2011):

1. **SEND**: the broadcaster sends v to all;
2. **ECHO**: on the broadcaster's first SEND, a process echoes v to all;
3. **READY**: on ECHO(v) from more than (n+F)/2 processes, or READY(v) from
   F+1, a process sends READY(v) to all (once);
4. **DELIVER**: on READY(v) from 2F+1 processes, it delivers v.

## Specification

If at most F processes are Byzantine:

- **validity**: with a correct broadcaster, every correct process delivers
  its value;
- **no duplication** and **integrity**: at most once, and only the correct
  broadcaster's value;
- **consistency**: no two correct processes deliver different values;
- **totality**: if one correct process delivers, all do.

Assumptions: a full mesh, authenticated channels, comparable values.

## Outputs and oracles

- `outputs.Deliver` — the delivered value (once).
- `Delivered`, `DeliveredValue`, `CountCorrectDeliveries`,
  `AllCorrectDelivered`.

## Limits

- n > 3F is checked at start. Beyond F faulty processes the guarantees are
  gone, in two different ways: with crashes the quorums are out of reach and
  nobody delivers; with Byzantine processes the correct ones can deliver
  different values (a coalition of F+1: lesson 9, `TestSplitBrainBracha`).
- No retransmission: a process that was down while the votes went by may
  never deliver (it counts as faulty for totality).
- Values are identified by equality: a Byzantine `"1"` is not the
  broadcaster's `1` (`TestValuesComparedByEquality`); what a process sent and
  delivered survives restarts (`TestRecoveryCannotEquivocate`).

## Try it

```bash
go test ./examples/broadcast/bracha -v
go test ./pkg/adversary -run SplitBrain -v   # a coalition of F+1 breaks consistency
```
