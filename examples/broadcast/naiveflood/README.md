# Naive flooding

## Algorithm

The initiator sends a value to its neighbours; every node, on the first copy
it receives, delivers it and forwards it to every neighbour except the
sender. No acknowledgements, no retransmissions. It is the simplest
broadcast and the baseline the other examples improve on (see N. Lynch,
*Distributed Algorithms*, 1996, ch. 4).

## Specification

On a **reliable, connected** network (no losses, no crashes):

- **validity**: every node delivers the initiator's value;
- **no duplication**: each node delivers once;
- at most two messages cross each link.

## Outputs and oracles

- `outputs.Deliver` — the delivered value (once).
- `Received`, `ReceivedValue`, `AllReceived`, `CountCorrectDeliveries`.

## Limits

- A lost message, or a node down when the value goes by, can leave nodes
  without the value permanently (`TestNoRecoveryOfMissedValue`).
- A Byzantine node can forward a value of its own, and the nodes it reaches
  first deliver it (`TestByzantineForwarderBreaksIntegrity`).
- What a node delivered is on stable storage, so a restart does not deliver
  twice (`TestNoDuplicateAfterRestart`).

## Try it

```bash
go test ./examples/broadcast/naiveflood -v
go run ./cmd/example        # guided demos of flooding under failures
```

Compare it with [`ackflood`](../ackflood) under message loss
(`SimConfig.Loss: network.Bernoulli{P: 0.2}`).
