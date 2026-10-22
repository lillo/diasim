package core

import "iter"

// InFlight is a message the adversary sees when it is sent (OnSend).
type InFlight struct {
	// ID identifies the message.
	ID       MsgID
	From, To NodeID // From is the sender the receiver will see
	// Payload is nil if the channel is confidential (ThreatModel.Opaque) and
	// the sender is not a puppet.
	Payload any
	// SentAt is when it was sent.
	SentAt int64
	Delay  int64 // the delay the channel gave it
}

// Fate is the adversary's decision on a message in flight. The zero Fate
// lets the message through unchanged.
type Fate struct {
	Drop     bool   // the message is lost (ThreatModel.Drop)
	Delay    int64  // > 0: the new delay (asynchrony: always allowed)
	Copies   int    // extra deliveries of the same message (ThreatModel.Replay)
	Redirect bool   // deliver to To instead of the receiver (ThreatModel.Tamper)
	To       NodeID // the new receiver, with Redirect
	Replace  any    // != nil: deliver this payload instead (ThreatModel.Tamper)
}

// Budget limits what the adversary can do during the run. The initial
// coalition (ByzantineConfig) does not count against it.
type Budget struct {
	// Allowances: how many it may do; 0 is none.
	Corruptions int // nodes it can corrupt during the run
	Crashes     int // nodes it can crash

	// Caps on what it does; 0 is no cap.
	Simultaneous int // nodes corrupted at the same time, initial coalition included
	Links        int // links on which it can change the fate of messages

	// Delay is the time a corruption takes to become effective after it is
	// decided (0: at once).
	Delay int64
}

// View is what the adversary can observe. With ThreatModel.Knowledge =
// Observed, Inspect and Emissions show only corrupted nodes.
type View interface {
	// Now returns the time of the instant being processed.
	Now() int64
	// Nodes returns the IDs of all the nodes.
	Nodes() []NodeID
	// Names returns the table of the nodes, to print them by name.
	Names() Nodes
	// Neighbors yields the neighbours of a node.
	Neighbors(id NodeID) iter.Seq[NodeID]
	// Inspect returns a read-only view of a node's state (an empty view
	// for a node the adversary cannot see).
	Inspect(id NodeID) NodeView
	// Emissions returns the outputs a node emitted (nil for a node the
	// adversary cannot see).
	Emissions(id NodeID) []Emission
	// IsByzantine reports whether a node is a puppet (Byzantine).
	IsByzantine(id NodeID) bool
	// IsCrashed reports whether a node is crashed.
	IsCrashed(id NodeID) bool
	// Correct returns the nodes neither corrupted nor crashed.
	Correct() []NodeID
	// Knowledge returns the payloads the adversary has seen, in order
	// (ThreatModel.Knowledge = Observed; nil otherwise).
	Knowledge() []any
	// Rand returns the adversary's own stream.
	Rand() *Rand
}

// Control is the view plus the actions of the adversary. An action the
// threat model or the budget does not allow is refused: it returns an error
// and the refusal is recorded in the trace (ADV_REFUSED).
//
// A node never changes status in the middle of an instant: Corrupt, Crash
// and Release called while an instant is processed (from OnSend or
// OnEvent) are checked at once and take effect when the instant closes, in
// the order they were called, before OnInstant; called from Start or
// OnInstant, they take effect at once.
type Control interface {
	View
	// Corrupt makes a node a puppet, after Budget.Delay.
	Corrupt(id NodeID) error
	// Release gives a puppet back: it restarts clean, as a correct node
	// (mobile adversary).
	Release(id NodeID) error
	// Crash crashes a node; it stays down unless the failure model recovers
	// it.
	Crash(id NodeID) error
	// Slow multiplies the delay of the messages a node sends by factor until
	// the given time (a slow node; the effect of a denial of service).
	Slow(id NodeID, factor float64, until int64) error
	// Inject sends a message with sender from: a puppet, or any node with
	// ThreatModel.Forge.
	Inject(from, to NodeID, payload any, delay int64) error
	// Redeliver delivers again a message the adversary has seen
	// (ThreatModel.Replay), on a link; to another receiver than the
	// original one it also needs ThreatModel.Tamper.
	Redeliver(id MsgID, to NodeID, delay int64) error
	// Puppets returns the corrupted nodes.
	Puppets() []NodeID
	// Budget returns the limits of the adversary (ByzantineConfig.Budget).
	Budget() Budget
}
