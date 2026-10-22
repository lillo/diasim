package adversary

import (
	"sort"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
)

// SplitBrain is the coordinated equivocation of a coalition: the correct
// nodes are split once, at the start, into two groups, and every puppet
// tells group 0 one thing and group 1 another — the same split for all of
// them, which a coalition of independent liars cannot achieve. It is the
// attack that breaks agreement when the coalition reaches a third of the
// nodes.
//
//	Adversary: &adversary.SplitBrain{Lie: func(p any, group int) any {
//		if m, ok := p.(bracha.Msg); ok {
//			m.Value = []string{"x", "y"}[group]
//			return m
//		}
//		return p
//	}}
type SplitBrain struct {
	Base
	// Lie returns the payload to send to a node of the given group instead
	// of the honest payload (return it unchanged to tell the truth).
	Lie func(payload any, group int) any

	groups map[core.NodeID]int
}

// Start splits the correct nodes at random into two halves.
func (s *SplitBrain) Start(ctl core.Control) {
	correct := ctl.Correct()
	ctl.Rand().Shuffle(len(correct), func(i, j int) { correct[i], correct[j] = correct[j], correct[i] })
	s.groups = make(map[core.NodeID]int, len(correct))
	for i, id := range correct {
		s.groups[id] = i % 2
	}
}

// Group returns the group of a correct node (for oracles and tests).
func (s *SplitBrain) Group(id core.NodeID) int { return s.groups[id] }

// OnEvent runs the honest algorithm and rewrites its messages.
func (s *SplitBrain) OnEvent(p *core.Puppet, _ core.Event) {
	for _, a := range p.Honest() {
		if a.IsSend() {
			a = a.WithPayload(s.Lie(a.Payload(), s.groups[a.To()]))
		}
		p.Perform(a)
	}
}

// ChaseLeader corrupts every node that becomes leader, within the budget:
// after each instant it looks at the leader the correct nodes recognise
// (outputs.Leader, the majority among them) and corrupts it. The puppets
// then do what Behavior says (silent by default). With Budget.Delay the
// adversary reacts with a delay, as an attack that needs time to take over a
// node. The number of corruptions is limited by
// ByzantineConfig.Budget.Corruptions.
type ChaseLeader struct {
	Base
	// Behavior is what a corrupted leader does; nil: it stays silent.
	Behavior func(p *core.Puppet, ev core.Event)
	// Chased lists the leaders corrupted, in order (in the last run).
	Chased []core.NodeID
}

// Start forgets the leaders chased in an earlier run.
func (c *ChaseLeader) Start(core.Control) { c.Chased = nil }

// OnEvent runs Behavior (silent by default).
func (c *ChaseLeader) OnEvent(p *core.Puppet, ev core.Event) {
	if c.Behavior != nil {
		c.Behavior(p, ev)
		return
	}
	p.Honest() // keep the state up to date, send nothing
}

// OnInstant corrupts the current leader.
func (c *ChaseLeader) OnInstant(ctl core.Control) {
	l := CurrentLeader(ctl)
	if l == core.NoNode || ctl.IsCorrupted(l) || ctl.IsCrashed(l) {
		return
	}
	if ctl.Corrupt(l) == nil {
		c.Chased = append(c.Chased, l)
	}
}

// CurrentLeader is the leader recognised by most correct nodes, according
// to their last outputs.Leader (core.NoNode if none). Ties go to the
// smallest ID.
func CurrentLeader(v core.View) core.NodeID {
	votes := map[core.NodeID]int{}
	for _, id := range v.Correct() {
		last := core.NoNode
		for _, e := range v.Emissions(id) {
			if e.Name == outputs.Leader.Name() && e.Instance == "" {
				last, _ = e.Value.(core.NodeID)
			}
		}
		if last != core.NoNode {
			votes[last]++
		}
	}
	best, n := core.NoNode, 0
	for l, c := range votes {
		if c > n || (c == n && l < best) {
			best, n = l, c
		}
	}
	return best
}

// NetEclipse isolates a victim at the network level, as an attacker that
// owns its links (a BGP hijack): the messages between the victim and the
// correct nodes are dropped, so that it talks only to the adversary's
// puppets. It needs ThreatModel.Drop; Let, if set, lets some messages
// through.
type NetEclipse struct {
	Base
	Victim core.NodeID                // the node cut off
	Let    func(m core.InFlight) bool // messages to let through anyway; nil: none
}

// OnSend drops the victim's traffic with correct nodes.
func (e *NetEclipse) OnSend(ctl core.Control, m core.InFlight) core.Fate {
	if m.From != e.Victim && m.To != e.Victim {
		return core.Fate{}
	}
	other := m.From
	if other == e.Victim {
		other = m.To
	}
	if ctl.IsCorrupted(other) || (e.Let != nil && e.Let(m)) {
		return core.Fate{}
	}
	return core.Fate{Drop: true}
}

// Replay delivers again, After time units later, the messages it sees in
// flight (those Filter accepts; all if nil). It needs ThreatModel.Replay.
type Replay struct {
	Base
	After  int64                      // the delay of the replay after the original send
	Filter func(m core.InFlight) bool // the messages to replay; nil: all

	queue []replayed
}

// Start forgets the messages seen in an earlier run.
func (r *Replay) Start(core.Control) { r.queue = nil }

type replayed struct {
	id core.MsgID
	to core.NodeID
	at int64
}

// OnSend remembers the messages to replay.
func (r *Replay) OnSend(ctl core.Control, m core.InFlight) core.Fate {
	if r.Filter == nil || r.Filter(m) {
		r.queue = append(r.queue, replayed{id: m.ID, to: m.To, at: m.SentAt + r.After})
	}
	return core.Fate{}
}

// OnInstant replays the messages whose time has come.
func (r *Replay) OnInstant(ctl core.Control) {
	sort.SliceStable(r.queue, func(i, j int) bool { return r.queue[i].at < r.queue[j].at })
	i := 0
	for ; i < len(r.queue) && r.queue[i].at <= ctl.Now(); i++ {
		ctl.Redeliver(r.queue[i].id, r.queue[i].to, 1)
	}
	r.queue = r.queue[i:]
}
