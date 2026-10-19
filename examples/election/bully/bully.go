// Package bully implements the Bully leader election algorithm (H.
// Garcia-Molina, "Elections in a Distributed Computing System", IEEE
// Transactions on Computers C-31(1), 1982; see also Coulouris et al.,
// "Distributed Systems: Concepts and Design", §15.3).
//
// Every process has a distinct priority — its position in Algorithm.Cluster,
// the last being the highest — and the highest-priority process that is
// alive must become the coordinator (the leader):
//
//   - A process starts an election by sending ELECTION to every higher
//     process. If none answers within T, it becomes leader and sends
//     COORDINATOR to all; if one answers, it waits for a COORDINATOR within
//     T′, and starts a new election if none comes.
//   - A process that receives ELECTION from a lower process answers, and
//     starts its own election unless it is already running one. If it is
//     the leader, it also sends COORDINATOR to that process.
//   - A process that receives COORDINATOR (or a heartbeat) from a lower
//     process starts an election: it "bullies" the lower one.
//   - The leader sends a heartbeat every H; a process that hears nothing
//     from its leader for L starts an election. A process that starts, or
//     restarts after a crash, starts an election.
//
// Assumptions (the algorithm needs them; DIASIM lets you break them on
// purpose): a full mesh; crash-recovery failures; a synchronous system,
// i.e. every message is delivered within MaxDelay (use a delay model
// bounded by MaxDelay) and processing takes no time. The timeouts follow:
// T = 2·MaxDelay + 1, T′ = T + 2·MaxDelay, H = MaxDelay, L = H + MaxDelay + 1.
// With longer delays two processes may both believe to lead for a while,
// or a lower process may lead while a higher one is alive.
//
// Output: outputs.Leader, the leader a process recognises (core.NoNode while it
// does not know one).
package bully

import (
	"fmt"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
)

// ── Messages ─────────────────────────────────────────────────────────────────

// Election asks the higher processes whether one of them is alive.
type Election struct{}

// Answer tells a lower process that a higher one is alive.
type Answer struct{}

// Coordinator announces that the sender is the leader.
type Coordinator struct{}

// Heartbeat tells the processes that the leader is alive.
type Heartbeat struct{}

func (Election) String() string    { return "ELECTION" }
func (Answer) String() string      { return "ANSWER" }
func (Coordinator) String() string { return "COORDINATOR" }
func (Heartbeat) String() string   { return "HEARTBEAT" }

// ── State ────────────────────────────────────────────────────────────────────

var (
	leader   = core.NewVar[core.NodeID]("bully_leader") // the leader the process recognises
	electing = core.NewVar[bool]("bully_electing")      // an election of this process is running
	// started survives a crash: a process that finds it set is restarting.
	started = core.NewStableVar[bool]("bully_started")
)

var (
	answerWait = core.NewTimer("answerWait") // T: waiting for an ANSWER
	coordWait  = core.NewTimer("coordWait")  // T′: answered, waiting for a COORDINATOR
	heartbeat  = core.NewTimer("heartbeat")  // H: the leader's heartbeat
	leaderLost = core.NewTimer("leaderLost") // L: no news from the leader
)

// ── Algorithm ────────────────────────────────────────────────────────────────

// Algorithm is the Bully election.
type Algorithm struct {
	// Cluster lists every process in increasing priority.
	Cluster []core.NodeID
	// MaxDelay is the bound on message delays the algorithm assumes
	// (default 10).
	MaxDelay int64
}

func (a *Algorithm) delta() int64 {
	if a.MaxDelay > 0 {
		return a.MaxDelay
	}
	return 10
}

func (a *Algorithm) answerTimeout() int64 { return 2*a.delta() + 1 }
func (a *Algorithm) coordTimeout() int64  { return a.answerTimeout() + 2*a.delta() }
func (a *Algorithm) heartbeatEvery() int64 {
	return a.delta()
}
func (a *Algorithm) leaderTimeout() int64 { return a.heartbeatEvery() + a.delta() + 1 }

// priority is the position of a process in the cluster.
func (a *Algorithm) priority(id core.NodeID) int {
	for i, c := range a.Cluster {
		if c == id {
			return i
		}
	}
	panic(fmt.Sprintf("bully: node %d is not in the cluster %v", id, a.Cluster))
}

func (a *Algorithm) higher(n *core.Node) []core.NodeID {
	return a.Cluster[a.priority(n.ID())+1:]
}

func (a *Algorithm) others(n *core.Node) []core.NodeID {
	var out []core.NodeID
	for _, id := range a.Cluster {
		if id != n.ID() {
			out = append(out, id)
		}
	}
	return out
}

func setLeader(n *core.Node, id core.NodeID) {
	if leader.Get(n) != id {
		leader.Set(n, id)
		outputs.Leader.Emit(n, id)
	}
}

func (a *Algorithm) OnStart(n *core.Node) {
	if len(a.Cluster) == 0 {
		panic("bully: Algorithm.Cluster must list the processes in increasing priority")
	}
	// A restarted process knows no leader: its output must say so, not
	// keep the leader it knew before the crash.
	if started.Get(n) {
		outputs.Leader.Emit(n, core.NoNode)
	}
	started.Set(n, true)
	a.startElection(n)
}

func (a *Algorithm) OnMessage(n *core.Node, msg core.Message) {
	lower := a.priority(msg.From) < a.priority(n.ID())
	switch msg.Payload.(type) {
	case Election:
		if !lower {
			return
		}
		n.Send(msg.From, Answer{})
		if leader.Get(n) == n.ID() {
			n.Send(msg.From, Coordinator{})
		} else if !electing.Get(n) {
			a.startElection(n)
		}
	case Answer:
		if electing.Get(n) {
			answerWait.Stop(n)
			coordWait.Start(n, a.coordTimeout())
		}
	case Coordinator, Heartbeat:
		if lower {
			// A lower process leads while this one is alive: bully it.
			if !electing.Get(n) {
				a.startElection(n)
			}
			return
		}
		a.follow(n, msg.From)
	}
}

func (a *Algorithm) OnTick(n *core.Node) {
	switch {
	case answerWait.Fired(n): // no higher process answered
		a.becomeLeader(n)
	case coordWait.Fired(n): // a higher process answered but did not take over
		a.startElection(n)
	case heartbeat.Fired(n):
		n.Multicast(Heartbeat{}, a.others(n)...)
	case leaderLost.Fired(n): // the leader is suspected to have crashed
		setLeader(n, core.NoNode)
		a.startElection(n)
	}
}

func (a *Algorithm) startElection(n *core.Node) {
	electing.Set(n, true)
	coordWait.Stop(n)
	leaderLost.Stop(n)
	higher := a.higher(n)
	if len(higher) == 0 {
		a.becomeLeader(n)
		return
	}
	n.Multicast(Election{}, higher...)
	answerWait.Start(n, a.answerTimeout())
}

func (a *Algorithm) becomeLeader(n *core.Node) {
	electing.Set(n, false)
	answerWait.Stop(n)
	coordWait.Stop(n)
	leaderLost.Stop(n)
	setLeader(n, n.ID())
	n.Multicast(Coordinator{}, a.others(n)...)
	heartbeat.Every(n, a.heartbeatEvery())
}

// follow accepts a higher (or equal) process as leader.
func (a *Algorithm) follow(n *core.Node, l core.NodeID) {
	electing.Set(n, false)
	answerWait.Stop(n)
	coordWait.Stop(n)
	heartbeat.Stop(n)
	setLeader(n, l)
	leaderLost.Start(n, a.leaderTimeout())
}

// ── Oracles ──────────────────────────────────────────────────────────────────

// Leader returns the leader process id recognises in its state (core.NoNode if
// none): a white-box oracle, to check the outputs against the state. The
// other oracles read the outputs.
func Leader(sim *core.Simulator, id core.NodeID) core.NodeID { return leader.Get(sim.Inspect(id)) }

// Leaders returns the correct processes that recognise themselves as
// leader in their output (outputs.Leader).
func Leaders(sim *core.Simulator, ids []core.NodeID) []core.NodeID {
	last := outputs.Leader.Last(sim)
	var out []core.NodeID
	for _, id := range ids {
		if sim.IsCorrect(id) && last[id] == id {
			out = append(out, id)
		}
	}
	return out
}

// HighestCorrect returns the highest-priority correct process of the
// cluster: the one Bully must elect.
func HighestCorrect(sim *core.Simulator, cluster []core.NodeID) core.NodeID {
	for i := len(cluster) - 1; i >= 0; i-- {
		if sim.IsCorrect(cluster[i]) {
			return cluster[i]
		}
	}
	return core.NoNode
}

// Elected reports whether every correct process recognises the
// highest-priority correct process as leader, in its output
// (outputs.Leader).
func Elected(sim *core.Simulator, cluster []core.NodeID) bool {
	h := HighestCorrect(sim, cluster)
	if h == core.NoNode {
		return false
	}
	last := outputs.Leader.Last(sim)
	for _, id := range cluster {
		if l, ok := last[id]; sim.IsCorrect(id) && (!ok || l != h) {
			return false
		}
	}
	return true
}

// Done is a stop condition for SimConfig.StopWhen: the election is over
// (Elected). Bully never stops by itself: the leader keeps sending
// heartbeats.
func Done(cluster []core.NodeID) func(*core.Simulator) bool {
	return func(sim *core.Simulator) bool { return Elected(sim, cluster) }
}
