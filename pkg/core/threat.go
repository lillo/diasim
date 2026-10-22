package core

// ThreatModel is what the adversary can do to the messages of correct nodes
// (SimConfig.Threat). The zero value is the standard model of Byzantine
// fault tolerance: reliable, authenticated channels whose content the
// adversary can read, with arbitrary delays (asynchrony), and an adversary
// that knows the state of every node. A puppet's own messages are the
// adversary's: it can do anything with them.
type ThreatModel struct {
	Drop   bool // lose messages (unreliable links)
	Forge  bool // send messages with any sender (no authentication)
	Tamper bool // change the payload or the destination of messages in transit (no integrity)
	Replay bool // deliver again, or duplicate, messages it has seen
	Opaque bool // cannot read the payloads of correct nodes (confidential channels)
	// Knowledge is what the adversary knows: everything (Full) or only what
	// it has seen (Observed: payloads in transit it can read, messages
	// received by its puppets, its puppets' state).
	Knowledge KnowledgeModel
}

// KnowledgeModel says what the adversary knows.
type KnowledgeModel uint8

const (
	// Full: the state and outputs of every node (the "full information"
	// adversary of Byzantine fault tolerance).
	Full KnowledgeModel = iota
	// Observed: only what it has seen (the Dolev-Yao attacker).
	Observed
)

// DolevYao is the Dolev-Yao threat model: the network is the attacker,
// which reads, drops, forges, modifies and replays any message and knows only
// what it has seen. It becomes meaningful with cryptographic payloads, which
// limit what it can build (roadmap: pkg/crypto).
func DolevYao() ThreatModel {
	return ThreatModel{Drop: true, Forge: true, Tamper: true, Replay: true, Knowledge: Observed}
}

// LossModel decides whether a message is lost (SimConfig.Loss). It draws
// from the sending node's own loss stream. Ready-made models are in package
// network.
type LossModel interface {
	// Lost reports whether a message from one node to another is lost,
	// drawing from rng.
	Lost(rng *Rand, from, to NodeID, payload any) bool
}
