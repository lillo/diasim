# Flooding with acknowledgements

## Algorithm

Flooding made reliable by retransmission:

- **FLOOD(v)**: on the first one a node delivers v and forwards it to every
  neighbour except the sender; every FLOOD is acknowledged;
- **ACK**: the neighbour has the value, no more retransmissions to it;
- every `RetryInterval` (a field of the algorithm, default 5; set it above
  the longest round trip) a node retransmits to the neighbours that have not
  acknowledged yet;
- a node that restarts with the value sends it to every neighbour again:
  which of them acknowledged it was lost in the crash;
- **HELLO**: a node that starts or restarts without the value asks its
  neighbours for it.

## Specification

With crash-recovery faults, message losses and link failures, if the network
of the nodes that eventually stay up is connected:

- **validity**: every such node delivers the initiator's value;
- **no duplication**: once, also across restarts (stable storage);
- **integrity**: only the initiator's value — with no Byzantine node.

## Outputs and oracles

- `outputs.Deliver` — the delivered value (once).
- `Received`, `ReceivedValue`, `AllReceived`, `CountCorrectDeliveries`.

## Limits

- A node retransmits forever to a neighbour that never acknowledges (crashed
  permanently, or Byzantine and silent): runs under such faults need a horizon
  (`SimConfig.MaxTime`).
- No Byzantine tolerance: a node can inject a value of its own, and under
  attack the nodes disagree (see the broadcast campaign, `cmd/broadcast`).

## Try it

```bash
go test ./examples/broadcast/ackflood -v
```

`TestSpecificationUnderTransientFaults` checks the specification with every
fault above at once; `TestValidityWithLosses` loses 30% of the messages: try
higher loss rates and count the messages (`experiment.Messages()` in a
campaign).
