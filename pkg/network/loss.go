// Package network contains channel models for DIASIM: what happens to a
// message on its way (core.LossModel; delays are core.DelayModel).
package network

import (
	"math/rand"

	"diasim/pkg/core"
)

// Bernoulli loses each message independently with probability P.
type Bernoulli struct{ P float64 }

// Lost implements core.LossModel.
func (b Bernoulli) Lost(rng *rand.Rand, _, _ core.NodeID, _ any) bool {
	return b.P > 0 && rng.Float64() < b.P
}
