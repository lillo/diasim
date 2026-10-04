package core

// ByzantineConfig configures Byzantine fault injection.
type ByzantineConfig struct {
	// ByzantineNodeRate is the fraction of nodes to mark as Byzantine.
	// e.g. 0.33 means ~1/3 of nodes will be Byzantine.
	ByzantineNodeRate float64

	// Adversary governs the Byzantine nodes (see Adversary; ready-made ones
	// in package adversary).
	Adversary Adversary

	// FixedByzantineNodes, if non-empty, overrides ByzantineNodeRate
	// and marks exactly these nodes as Byzantine.
	FixedByzantineNodes []NodeID

	// Budget limits what the adversary does during the run (corruptions,
	// crashes, links); the nodes above are the initial coalition.
	Budget Budget
}
