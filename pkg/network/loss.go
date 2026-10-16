// Package network contains channel models for DIASIM: what happens to a
// message on its way.
//
// A loss model (core.LossModel) decides whether a message is lost; it is
// set in SimConfig.Loss and draws from the sending node's own random
// stream, so losses are reproducible and do not depend on other nodes:
//
//	cfg.Loss = network.Bernoulli{P: 0.1} // lose 10% of the messages
//
// Delays are the job of core.DelayModel (core.FixedDelay, core.SeededDelay).
// A lost message is recorded in the trace and never delivered; algorithms
// that tolerate losses retransmit (see examples/broadcast/ackflood).
package network

import (
	"math/rand"

	"github.com/lillo/diasim/pkg/core"
)

// Bernoulli loses each message independently with probability P.
type Bernoulli struct {
	P float64 // the probability that a message is lost, in [0, 1]
}

// Lost implements core.LossModel.
func (b Bernoulli) Lost(rng *rand.Rand, _, _ core.NodeID, _ any) bool {
	return b.P > 0 && rng.Float64() < b.P
}
