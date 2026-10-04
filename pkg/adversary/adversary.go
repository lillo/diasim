// Package adversary contains ready-made adversaries for DIASIM (the
// interface is core.Adversary) and the building blocks to write new ones.
//
//	sim := core.New(core.SimConfig{...,
//		Byzantine: &core.ByzantineConfig{
//			FixedByzantineNodes: []core.NodeID{"N5", "N6"},
//			Adversary:           adversary.Intercept(adversary.Silent{}),
//		}})
package adversary

import (
	"math/rand"

	"diasim/pkg/core"
)

// Base implements every method of core.Adversary as "behave correctly and
// let every message through": embed it and override what the attack needs.
type Base struct{}

// Start does nothing.
func (Base) Start(core.Control) {}

// OnEvent makes the puppet behave correctly.
func (Base) OnEvent(p *core.Puppet, _ core.Event) { p.Perform(p.Honest()...) }

// OnSend lets the message through.
func (Base) OnSend(core.Control, core.InFlight) core.Fate { return core.Fate{} }

// OnInstant does nothing.
func (Base) OnInstant(core.Control) {}

// ── Per-send interceptors (the adversaries of the first DIASIM) ─────────────

// Interceptor rewrites each message a corrupted node sends: it returns the
// messages actually sent instead (none, the same, modified, several).
type Interceptor interface {
	InterceptSend(from core.NodeID, action core.Action, neighbors []core.NodeID, rng *rand.Rand) []core.Action
}

// Intercept turns an interceptor into a local adversary: every puppet
// behaves correctly, except that each of its sends goes through the
// interceptor.
func Intercept(ic Interceptor) core.Adversary { return intercepting{ic: ic} }

type intercepting struct {
	Base
	ic Interceptor
}

func (intercepting) Local() {}

func (a intercepting) OnEvent(p *core.Puppet, _ core.Event) {
	for _, act := range p.Honest() {
		if act.IsSend() {
			p.Perform(a.ic.InterceptSend(p.ID(), act, p.Neighbors(), p.Rand())...)
		} else {
			p.Perform(act)
		}
	}
}

// Silent drops every message of the corrupted nodes: to the others they
// look crashed, but they still receive messages and update their state.
type Silent struct{}

func (Silent) InterceptSend(core.NodeID, core.Action, []core.NodeID, *rand.Rand) []core.Action {
	return nil
}

// Corrupting replaces the payload of every message with a fixed value.
type Corrupting struct{ CorruptedValue any }

func (c Corrupting) InterceptSend(_ core.NodeID, a core.Action, _ []core.NodeID, _ *rand.Rand) []core.Action {
	return []core.Action{a.WithPayload(c.CorruptedValue)}
}

// Equivocating replaces the payload of each message, with probability
// CorruptFraction, with a fixed value: different nodes are told different
// things, at random. (For a coordinated equivocation see SplitBrain.)
type Equivocating struct {
	CorruptedValue  any
	CorruptFraction float64
}

func (e Equivocating) InterceptSend(_ core.NodeID, a core.Action, _ []core.NodeID, rng *rand.Rand) []core.Action {
	if rng.Float64() < e.CorruptFraction {
		a = a.WithPayload(e.CorruptedValue)
	}
	return []core.Action{a}
}

// ForgeAndFlood replaces every message with a forged one sent to all the
// neighbours.
type ForgeAndFlood struct{ ForgedValue any }

func (f ForgeAndFlood) InterceptSend(_ core.NodeID, _ core.Action, neighbors []core.NodeID, _ *rand.Rand) []core.Action {
	out := make([]core.Action, 0, len(neighbors))
	for _, nb := range neighbors {
		out = append(out, core.Action{Type: core.ActionSend, SendTo: nb, Payload: f.ForgedValue})
	}
	return out
}
