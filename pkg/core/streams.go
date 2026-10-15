package core

import (
	"math/rand"
	randv2 "math/rand/v2"
)

// Random streams (roadmap item C2). Every random choice of a run draws from
// a stream that belongs to one component — and, where it makes sense, to one
// node:
//
//	delays           one stream per sending node (SeededDelay)
//	delay.static     the values FixedDelay and PerLinkDelay fix at the start
//	failures         the random failure schedule (FailureConfig)
//	byzantine        the choice of Byzantine nodes (ByzantineNodeRate)
//	adversary        one stream per Byzantine node
//	algorithm        one stream per node (Node.Rand)
//	loss             one stream per sending node (LossModel)
//	adversary.global the adversary's own stream (View.Rand)
//
// A stream is derived from (Seed, Replication, component, node) with the
// SplitMix64 mixing function, not by adding integers: nearby seeds and
// replications give unrelated streams, and the streams of two components or
// two nodes never coincide. Consequences:
//
//   - a change that makes one component draw more or fewer numbers (another
//     delay model, an algorithm that uses Node.Rand more) leaves the choices
//     of the other components unchanged;
//   - each node draws from its own streams in its own order, so the two
//     engines make the same random choices and run the same execution;
//   - Seed is the seed of the run and Replication numbers its independent
//     repetitions (the ns-3 model: same seed, different run numbers).
//
// The generator is PCG (math/rand/v2), wrapped as a math/rand Source: 16
// bytes of state per stream, so a stream per node is affordable at a million
// nodes.

// splitmix64 is the finalizer of SplitMix64: a bijective mix of 64 bits.
func splitmix64(z uint64) uint64 {
	z += 0x9e3779b97f4a7c15
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// fnv64 hashes a string (FNV-1a).
func fnv64(s string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}

// streams derives the random streams of a run.
type streams struct{ base uint64 }

func newStreams(seed int64, replication int) streams {
	return streams{base: splitmix64(splitmix64(uint64(seed)) ^ splitmix64(uint64(replication)+0x5bd1e995))}
}

// key is the 128-bit seed of the stream of a component and a node ("" for
// a component-wide stream).
func (s streams) key(component string, node NodeID) (uint64, uint64) {
	h := splitmix64(s.base ^ fnv64(component))
	h = splitmix64(h ^ fnv64(string(node)))
	return h, splitmix64(h)
}

func (s streams) rand(component string, node NodeID) *rand.Rand {
	a, b := s.key(component, node)
	return rand.New(&pcgSource{randv2.NewPCG(a, b)})
}

// pcgSource adapts PCG to the math/rand Source64 interface, which the
// adversary API and Node.Rand expose.
type pcgSource struct{ p *randv2.PCG }

func (s *pcgSource) Uint64() uint64 { return s.p.Uint64() }
func (s *pcgSource) Int63() int64   { return int64(s.p.Uint64() >> 1) }
func (s *pcgSource) Seed(seed int64) {
	s.p.Seed(splitmix64(uint64(seed)), splitmix64(splitmix64(uint64(seed))))
}

// Stream components.
const (
	streamDelays      = "delays"
	streamStaticDelay = "delay.static"
	streamFailures    = "failures"
	streamByzantine   = "byzantine"
	streamAdversary   = "adversary"
	streamAlgorithm   = "algorithm"
	streamLoss        = "loss"
	streamAdvGlobal   = "adversary.global"
)

// nodeStreams are a node's own streams, created when first used.
type nodeStreams struct {
	src       streams
	delays    *rand.Rand
	adversary *rand.Rand
	algorithm *rand.Rand
	loss      *rand.Rand
}

func (ns *nodeStreams) get(slot **rand.Rand, component string, id NodeID) *rand.Rand {
	if *slot == nil {
		*slot = ns.src.rand(component, id)
	}
	return *slot
}

// Rand returns the node's own random stream, for randomized algorithms
// (gossip targets, randomized timeouts, coins). It is reproducible,
// independent of every other node's and of the simulator's own choices,
// the same in both engines, and continues across restarts.
func (n *Node) Rand() *rand.Rand { return n.rnd.get(&n.rnd.algorithm, streamAlgorithm, n.id) }

func (n *Node) delayRand() *rand.Rand { return n.rnd.get(&n.rnd.delays, streamDelays, n.id) }

func (n *Node) adversaryRand() *rand.Rand { return n.rnd.get(&n.rnd.adversary, streamAdversary, n.id) }

func (n *Node) lossRand() *rand.Rand { return n.rnd.get(&n.rnd.loss, streamLoss, n.id) }
