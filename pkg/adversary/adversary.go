// Package adversary contains ready-made adversaries for DIASIM (the
// interface is core.Adversary) and the building blocks to write new ones.
//
// An adversary governs the corrupted nodes of a run — its puppets — and,
// within the threat model of the run (core.ThreatModel, SimConfig.Threat),
// the messages of the correct ones. It is set in SimConfig.Byzantine:
//
//	sim := core.New(core.SimConfig{...,
//		Byzantine: &core.ByzantineConfig{
//			FixedByzantineNodes: nodes.IDs("N5", "N6"),
//			Adversary:           adversary.Intercept(adversary.Silent{}),
//		}})
//
// # Building blocks
//
// Base implements every method of core.Adversary as "behave correctly and
// let every message through": embed it and override only what the attack
// changes. Intercept turns an Interceptor — a value that rewrites each
// message a puppet sends — into an adversary; Silent, Corrupting and
// Equivocating are interceptors.
//
// # Local and global adversaries
//
// A local adversary acts on each puppet on its own, in OnEvent only:
// Intercept(...) and ForgeAndFlood. A global adversary coordinates its
// puppets, watches the whole run or acts on messages in flight (Start,
// OnSend, OnInstant): SplitBrain, ChaseLeader, NetEclipse, Replay.
//
// # Strategies
//
//   - Silent, Corrupting, Equivocating: per-message rewriting of the
//     puppets' sends (crash-like silence, a fixed value, a random
//     equivocation).
//   - ForgeAndFlood: the puppets replace their messages with a forged one
//     sent to every neighbour, at most once per unit of time (a flood with
//     a bounded bandwidth).
//   - SplitBrain: a coalition that tells the same half of the correct nodes
//     one thing and the other half another (coordinated equivocation).
//   - ChaseLeader: an adaptive adversary that corrupts every node that
//     becomes leader, within core.Budget.
//   - NetEclipse: cuts a victim off from the correct nodes at the network
//     level (needs ThreatModel.Drop).
//   - Replay: delivers messages in flight again, later (needs
//     ThreatModel.Replay).
//
// # Writing an adversary
//
// Embed Base and override the methods the attack needs. In OnEvent, Puppet.Honest returns what the correct algorithm would do; the
// adversary performs it, changes it or replaces it. A puppet's own
// messages are the adversary's to change; acting on the messages of correct
// nodes (dropping, forging, tampering, replaying) is allowed only by the
// threat model, and refused actions are recorded in the trace
// (ADV_REFUSED).
package adversary

import (
	"github.com/lillo/diasim/pkg/core"
	"slices"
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

// ── Per-send interceptors ────────────────────────────────────────────────────

// Interceptor rewrites each message a corrupted node sends: it returns the
// messages actually sent instead (none, the same, modified, several).
type Interceptor interface {
	// InterceptSend receives the send action of puppet from, the puppet's
	// neighbours and the adversary's random stream for that puppet.
	InterceptSend(from core.NodeID, action core.Action, neighbors []core.NodeID, rng *core.Rand) []core.Action
}

// Intercept turns an interceptor into a local adversary: every puppet
// behaves correctly, except that each of its sends goes through the
// interceptor.
func Intercept(ic Interceptor) core.Adversary { return intercepting{ic: ic} }

type intercepting struct {
	Base
	ic Interceptor
}

func (a intercepting) OnEvent(p *core.Puppet, _ core.Event) {
	for _, act := range p.Honest() {
		if act.IsSend() {
			p.Perform(a.ic.InterceptSend(p.ID(), act, slices.Collect(p.Neighbors()), p.Rand())...)
		} else {
			p.Perform(act)
		}
	}
}

// Silent drops every message of the corrupted nodes: to the others they
// look crashed, but they still receive messages and update their state.
type Silent struct{}

// InterceptSend sends nothing.
func (Silent) InterceptSend(core.NodeID, core.Action, []core.NodeID, *core.Rand) []core.Action {
	return nil
}

// Corrupting replaces the payload of every message with a fixed value.
type Corrupting struct {
	CorruptedValue any // the payload sent in place of every honest one
}

// InterceptSend sends the message with CorruptedValue as payload.
func (c Corrupting) InterceptSend(_ core.NodeID, a core.Action, _ []core.NodeID, _ *core.Rand) []core.Action {
	return []core.Action{a.WithPayload(c.CorruptedValue)}
}

// Equivocating replaces the payload of each message, with probability
// CorruptFraction, with a fixed value: different nodes are told different
// things, at random. (For a coordinated equivocation see SplitBrain.)
type Equivocating struct {
	CorruptedValue  any     // the payload of the corrupted messages
	CorruptFraction float64 // the probability that a message is corrupted
}

// InterceptSend corrupts the message with probability CorruptFraction.
func (e Equivocating) InterceptSend(_ core.NodeID, a core.Action, _ []core.NodeID, rng *core.Rand) []core.Action {
	if rng.Float64() < e.CorruptFraction {
		a = a.WithPayload(e.CorruptedValue)
	}
	return []core.Action{a}
}

// ForgeAndFlood makes the corrupted nodes send a forged message to all
// their neighbours in place of their own messages, at most once per unit of
// time: a flood with a bounded bandwidth. (Without the bound, the corrupted
// nodes and the reactions of the correct ones feed each other, and the
// number of messages grows without limit within a few units of time.)
//
//	Adversary: &adversary.ForgeAndFlood{ForgedValue: Coordinator{}}
type ForgeAndFlood struct {
	Base
	ForgedValue any // the payload of the flood

	flooded map[core.NodeID]int64 // the time of each puppet's last flood, plus 1
}

// Start forgets the floods of an earlier run.
func (f *ForgeAndFlood) Start(core.Control) { f.flooded = nil }

// OnEvent runs the honest algorithm, keeps its actions other than sends
// (timers, state), and, if the puppet would send and has not flooded at
// this time yet, sends ForgedValue to every neighbour.
func (f *ForgeAndFlood) OnEvent(p *core.Puppet, _ core.Event) {
	sends := false
	for _, act := range p.Honest() {
		if act.IsSend() {
			sends = true
		} else {
			p.Perform(act)
		}
	}
	if f.flooded == nil {
		f.flooded = map[core.NodeID]int64{}
	}
	if sends && f.flooded[p.ID()] != p.Now()+1 {
		f.flooded[p.ID()] = p.Now() + 1
		for nb := range p.Neighbors() {
			p.Send(nb, f.ForgedValue)
		}
	}
}
