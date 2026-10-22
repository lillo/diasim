// Package raft implements the Raft consensus algorithm as specified in
// "In Search of an Understandable Consensus Algorithm (Extended Version)" by
// D. Ongaro and J. Ousterhout (https://raft.github.io/): leader election and
// log replication (Figure 2, §5), the no-op entry a new leader appends
// (§8), and, as options, the Pre-Vote and CheckQuorum extensions that keep a
// partitioned or rejoining server from disrupting the cluster (Ongaro's
// dissertation: Pre-Vote §9.6, CheckQuorum §6.2, the refusal of votes while
// a leader is heard §4.2.3).
//
// Model and assumptions:
//   - The cluster is fixed (Algorithm.Cluster, or the node and its
//     neighbours, which requires a full mesh) and every server can send to
//     every other.
//   - currentTerm, votedFor and the log are on stable storage
//     (core.NewStableVar): they survive a crash and the clean restart that
//     follows. So is lastApplied, so that a restarted server does not apply
//     (and output) its entries twice.
//   - Messages may be delayed arbitrarily and reordered; requests and
//     replies are messages, not remote procedure calls, so replies carry
//     what the receiver needs to match them (the term, and the index a
//     follower matched).
//   - Election timeouts are random in [ElectionTimeout, 2·ElectionTimeout).
//   - Faults are crashes (with recovery) and message delays or losses.
//     Raft does not tolerate Byzantine servers: a Byzantine leader can get
//     an invented entry committed by some servers and not by others
//     (TestByzantineLeaderBreaksSafety), and with PreVote or CheckQuorum a
//     server that forges heartbeats can stop elections altogether
//     (TestForgedHeartbeatsFreezePreVote).
//
// One server, the Initiator, also acts as the client: it submits Values to
// the leader it knows, and submits again, every RetryInterval, the values
// not yet committed (a leader ignores values already in its log). Values
// must be distinct and comparable as text.
//
// Outputs: outputs.Commit for every value applied to the state machine, in
// log order (no-op entries are not output); outputs.Leader for the leader a
// server recognises (core.NoNode when it does not know one, e.g. after a new term
// starts); Elected (the term) when a server becomes leader.
package raft

import (
	"fmt"
	"slices"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
)

// Algorithm is a Raft server.
type Algorithm struct {
	// Cluster lists every server; empty means the node and its neighbours
	// (correct only on a full mesh).
	Cluster []core.NodeID
	// Initiator is the server that submits Values on behalf of a client.
	Initiator core.NodeID
	Values    []any

	// ElectionTimeout is the minimum election timeout (default 15); the
	// timeout is drawn uniformly in [ElectionTimeout, 2·ElectionTimeout).
	// It must be well above the time of a round trip (the paper's
	// broadcastTime << electionTimeout, §5.6): with delays up to d, use
	// about 10·d, or elections keep splitting the votes and the cluster
	// may never elect a leader, all the more on large clusters.
	ElectionTimeout int64
	// HeartbeatInterval is the period of the leader's AppendEntries
	// (default 5); it must be well below ElectionTimeout.
	HeartbeatInterval int64
	// RetryInterval is the period of the client's resubmissions (default 20).
	RetryInterval int64

	// PreVote: a server whose election timeout fires first asks a majority
	// whether it could win (without changing any term), and starts an
	// election only if they agree; a server that has heard from a leader
	// within the minimum election timeout refuses (pre-)votes.
	PreVote bool
	// CheckQuorum: a leader that has not heard from a majority within an
	// election timeout steps down; servers also refuse votes while they
	// hear from a leader, as with PreVote.
	//
	// Both add leader stickiness: a server that heard from a leader
	// recently neither votes nor moves to a higher term. It protects the
	// cluster from correct servers that disrupt it (cut off, they come back
	// with a higher term), but it trusts heartbeats: forged ones keep
	// servers attached to a leader that does not exist, and no election
	// succeeds. Plain Raft overrides them with a higher term.
	CheckQuorum bool
}

func (a *Algorithm) electionTimeout() int64 {
	if a.ElectionTimeout > 0 {
		return a.ElectionTimeout
	}
	return 15
}

func (a *Algorithm) heartbeatInterval() int64 {
	if a.HeartbeatInterval > 0 {
		return a.HeartbeatInterval
	}
	return 5
}

func (a *Algorithm) retryInterval() int64 {
	if a.RetryInterval > 0 {
		return a.RetryInterval
	}
	return 20
}

// ── Messages (Figure 2) ──────────────────────────────────────────────────────

// Entry is a log entry. A no-op entry carries no value.
type Entry struct {
	Term  int64
	Value any
	NoOp  bool
}

// RequestVote asks for a vote; with PreVote set it only asks whether the
// vote would be granted for Term, without changing anyone's term.
type RequestVote struct {
	Term         int64
	Candidate    core.NodeID
	LastLogIndex int
	LastLogTerm  int64
	PreVote      bool
}

// RequestVoteReply answers a RequestVote.
type RequestVoteReply struct {
	Term        int64
	VoteGranted bool
	PreVote     bool
}

// AppendEntries replicates entries (none for a heartbeat).
type AppendEntries struct {
	Term         int64
	Leader       core.NodeID
	PrevLogIndex int
	PrevLogTerm  int64
	Entries      []Entry
	LeaderCommit int
}

// AppendEntriesReply answers an AppendEntries. On success Match is the
// index of the last entry the follower now shares with the leader; on
// failure it is a hint for the next attempt (the follower's log length).
type AppendEntriesReply struct {
	Term    int64
	Success bool
	Match   int
}

// ClientRequest submits a value to the leader.
type ClientRequest struct{ Value any }

// Describe prints the message in the trace, with the candidate by name
// (core.Describer).
func (m RequestVote) Describe(ns core.Nodes) string {
	kind := "RequestVote"
	if m.PreVote {
		kind = "PreVote"
	}
	return fmt.Sprintf("%s(term=%d,cand=%s,last=%d@%d)", kind, m.Term, ns.Name(m.Candidate), m.LastLogIndex, m.LastLogTerm)
}

func (m RequestVoteReply) String() string {
	kind := "Vote"
	if m.PreVote {
		kind = "PreVoteReply"
	}
	return fmt.Sprintf("%s(term=%d,granted=%v)", kind, m.Term, m.VoteGranted)
}

// Describe prints the message in the trace, with the leader by name
// (core.Describer).
func (m AppendEntries) Describe(ns core.Nodes) string {
	return fmt.Sprintf("AppendEntries(term=%d,leader=%s,prev=%d@%d,n=%d,commit=%d)",
		m.Term, ns.Name(m.Leader), m.PrevLogIndex, m.PrevLogTerm, len(m.Entries), m.LeaderCommit)
}

func (m AppendEntriesReply) String() string {
	return fmt.Sprintf("AppendEntriesReply(term=%d,ok=%v,match=%d)", m.Term, m.Success, m.Match)
}

func (m ClientRequest) String() string { return fmt.Sprintf("ClientRequest(%v)", m.Value) }

// ── State ────────────────────────────────────────────────────────────────────

type role int

const (
	follower role = iota
	candidate
	leader
)

var (
	// Persistent state on all servers (Figure 2), on stable storage.
	currentTerm = core.NewStableVar[int64]("raft_currentTerm")
	votedFor    = core.NewStableVar[core.NodeID]("raft_votedFor")
	log         = core.NewStableVarWith("raft_log", func() []Entry { return nil })
	// lastApplied is volatile in the paper; here the state machine is the
	// output stream, which is durable, so lastApplied is too.
	lastApplied = core.NewStableVar[int]("raft_lastApplied")
	// started marks a server that has started once: finding it set, the
	// server is restarting. Not in the paper; it serves the outputs.
	started = core.NewStableVar[bool]("raft_started")

	// Volatile state on all servers.
	commitIndex = core.NewVar[int]("raft_commitIndex")
	roleOf      = core.NewVar[role]("raft_role")
	leaderID    = core.NewVar[core.NodeID]("raft_leader")
	// heardAt is when the server last heard from a current leader (votes
	// are refused within the minimum election timeout, with PreVote or
	// CheckQuorum).
	heardAt = core.NewVar[int64]("raft_heardAt")
	votes   = core.NewVarWith("raft_votes", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })

	// Volatile state on leaders.
	nextIndex  = core.NewVarWith("raft_nextIndex", func() map[core.NodeID]int { return map[core.NodeID]int{} })
	matchIndex = core.NewVarWith("raft_matchIndex", func() map[core.NodeID]int { return map[core.NodeID]int{} })
	acked      = core.NewVarWith("raft_acked", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
)

// Timers.
var (
	election  = core.NewTimer("election")
	heartbeat = core.NewTimer("heartbeat")
	quorum    = core.NewTimer("checkQuorum")
	retry     = core.NewTimer("clientRetry")
)

// Elected is output by a server when it becomes leader, with its term.
var Elected = core.NewOutput[int64]("raft_elected", core.Current)

// ── Helpers ──────────────────────────────────────────────────────────────────

func (a *Algorithm) cluster(n *core.Node) []core.NodeID {
	if len(a.Cluster) > 0 {
		return a.Cluster
	}
	return slices.AppendSeq([]core.NodeID{n.ID()}, n.Neighbors())
}

// majority is the size of a strict majority of the cluster.
func (a *Algorithm) majority(n *core.Node) int { return len(a.cluster(n))/2 + 1 }

func (a *Algorithm) others(n *core.Node) []core.NodeID {
	var out []core.NodeID
	for _, id := range a.cluster(n) {
		if id != n.ID() {
			out = append(out, id)
		}
	}
	return out
}

func lastIndexTerm(n *core.Node) (int, int64) {
	l := log.Get(n)
	if len(l) == 0 {
		return 0, 0
	}
	return len(l), l[len(l)-1].Term
}

// termAt is the term of the entry at (1-based) index i, 0 for i = 0.
func termAt(l []Entry, i int) int64 {
	if i <= 0 || i > len(l) {
		return 0
	}
	return l[i-1].Term
}

func (a *Algorithm) resetElectionTimer(n *core.Node) {
	t := a.electionTimeout()
	election.Start(n, t+n.Rand().Int64N(t))
}

func setLeader(n *core.Node, id core.NodeID) {
	if leaderID.Get(n) != id {
		leaderID.Set(n, id)
		outputs.Leader.Emit(n, id)
	}
}

// stepDown moves the server to term (if higher) as a follower.
func (a *Algorithm) stepDown(n *core.Node, term int64) {
	if term > currentTerm.Get(n) {
		currentTerm.Set(n, term)
		votedFor.Set(n, core.NoNode)
		setLeader(n, core.NoNode)
	}
	if roleOf.Get(n) != follower {
		roleOf.Set(n, follower)
		heartbeat.Stop(n)
		quorum.Stop(n)
		a.resetElectionTimer(n)
	}
}

// heardRecently: the server heard from a current leader within the minimum
// election timeout (leader stickiness, with PreVote or CheckQuorum).
func (a *Algorithm) heardRecently(n *core.Node) bool {
	if !a.PreVote && !a.CheckQuorum {
		return false
	}
	if roleOf.Get(n) == leader {
		return true
	}
	return leaderID.Get(n) != core.NoNode && n.Now()-heardAt.Get(n) < a.electionTimeout()
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (a *Algorithm) OnStart(n *core.Node) {
	roleOf.Set(n, follower)
	commitIndex.Set(n, lastApplied.Get(n))
	leaderID.Set(n, core.NoNode)
	// A restarted server knows no leader: its output must say so, not keep
	// the leader it knew before the crash.
	if started.Get(n) {
		outputs.Leader.Emit(n, core.NoNode)
	}
	started.Set(n, true)
	a.resetElectionTimer(n)
	if n.ID() == a.Initiator && len(a.Values) > 0 {
		retry.Every(n, a.retryInterval())
	}
}

func (a *Algorithm) OnMessage(n *core.Node, msg core.Message) {
	switch m := msg.Payload.(type) {
	case RequestVote:
		a.onRequestVote(n, msg.From, m)
	case RequestVoteReply:
		a.onRequestVoteReply(n, msg.From, m)
	case AppendEntries:
		a.onAppendEntries(n, msg.From, m)
	case AppendEntriesReply:
		a.onAppendEntriesReply(n, msg.From, m)
	case ClientRequest:
		a.onClientRequest(n, m.Value)
	}
}

func (a *Algorithm) OnTick(n *core.Node) {
	switch {
	case election.Fired(n):
		if a.PreVote {
			a.startPreVote(n)
		} else {
			a.startElection(n)
		}
	case heartbeat.Fired(n):
		a.broadcastAppendEntries(n)
	case quorum.Fired(n):
		a.checkQuorum(n)
	case retry.Fired(n):
		a.submit(n)
	}
}

// ── Election (§5.2) ──────────────────────────────────────────────────────────

// startPreVote asks whether an election for the next term could be won.
func (a *Algorithm) startPreVote(n *core.Node) {
	roleOf.Set(n, follower)
	votes.Set(n, map[core.NodeID]bool{n.ID(): true})
	idx, term := lastIndexTerm(n)
	a.resetElectionTimer(n)
	n.Multicast(RequestVote{Term: currentTerm.Get(n) + 1, Candidate: n.ID(),
		LastLogIndex: idx, LastLogTerm: term, PreVote: true}, a.others(n)...)
	a.maybeWin(n, true)
}

// startElection: increment currentTerm, vote for self, reset the election
// timer, send RequestVote to all other servers.
func (a *Algorithm) startElection(n *core.Node) {
	currentTerm.Set(n, currentTerm.Get(n)+1)
	votedFor.Set(n, n.ID())
	roleOf.Set(n, candidate)
	setLeader(n, core.NoNode)
	votes.Set(n, map[core.NodeID]bool{n.ID(): true})
	a.resetElectionTimer(n)
	idx, term := lastIndexTerm(n)
	n.Multicast(RequestVote{Term: currentTerm.Get(n), Candidate: n.ID(),
		LastLogIndex: idx, LastLogTerm: term}, a.others(n)...)
	a.maybeWin(n, false)
}

// upToDate: the candidate's log is at least as up-to-date as ours (§5.4.1).
func upToDate(n *core.Node, lastIndex int, lastTerm int64) bool {
	myIndex, myTerm := lastIndexTerm(n)
	return lastTerm > myTerm || (lastTerm == myTerm && lastIndex >= myIndex)
}

func (a *Algorithm) onRequestVote(n *core.Node, from core.NodeID, m RequestVote) {
	if m.PreVote {
		// Granted if the term would be current, the log is up to date, and
		// we have not heard from a leader recently. Nothing changes here.
		ok := m.Term > currentTerm.Get(n) && upToDate(n, m.LastLogIndex, m.LastLogTerm) && !a.heardRecently(n)
		n.Send(from, RequestVoteReply{Term: m.Term, VoteGranted: ok, PreVote: true})
		return
	}
	if a.heardRecently(n) && m.Term > currentTerm.Get(n) {
		// Leader stickiness: neither update the term nor vote.
		return
	}
	if m.Term > currentTerm.Get(n) {
		a.stepDown(n, m.Term)
	}
	granted := false
	if m.Term == currentTerm.Get(n) {
		v := votedFor.Get(n)
		if (v == core.NoNode || v == m.Candidate) && upToDate(n, m.LastLogIndex, m.LastLogTerm) {
			votedFor.Set(n, m.Candidate)
			granted = true
			a.resetElectionTimer(n)
		}
	}
	n.Send(from, RequestVoteReply{Term: currentTerm.Get(n), VoteGranted: granted})
}

func (a *Algorithm) onRequestVoteReply(n *core.Node, from core.NodeID, m RequestVoteReply) {
	if m.PreVote {
		if roleOf.Get(n) == follower && m.Term == currentTerm.Get(n)+1 && m.VoteGranted {
			votes.Get(n)[from] = true
			a.maybeWin(n, true)
		}
		return
	}
	if m.Term > currentTerm.Get(n) {
		a.stepDown(n, m.Term)
		return
	}
	if roleOf.Get(n) == candidate && m.Term == currentTerm.Get(n) && m.VoteGranted {
		votes.Get(n)[from] = true
		a.maybeWin(n, false)
	}
}

// maybeWin: a majority of (pre-)votes starts the election or makes the
// candidate leader.
func (a *Algorithm) maybeWin(n *core.Node, pre bool) {
	if len(votes.Get(n)) < a.majority(n) {
		return
	}
	if pre {
		a.startElection(n)
		return
	}
	if roleOf.Get(n) == candidate {
		a.becomeLeader(n)
	}
}

// becomeLeader: initialize nextIndex and matchIndex, append a no-op entry
// of the new term (§8: entries of earlier terms are committed only through
// one of the current term), send AppendEntries to everyone.
func (a *Algorithm) becomeLeader(n *core.Node) {
	roleOf.Set(n, leader)
	setLeader(n, n.ID())
	Elected.Emit(n, currentTerm.Get(n))
	election.Stop(n)
	log.Set(n, append(log.Get(n), Entry{Term: currentTerm.Get(n), NoOp: true}))
	last, _ := lastIndexTerm(n)
	next, match := map[core.NodeID]int{}, map[core.NodeID]int{}
	for _, id := range a.others(n) {
		next[id] = last
		match[id] = 0
	}
	nextIndex.Set(n, next)
	matchIndex.Set(n, match)
	acked.Set(n, map[core.NodeID]bool{})
	a.broadcastAppendEntries(n)
	heartbeat.Every(n, a.heartbeatInterval())
	if a.CheckQuorum {
		quorum.Every(n, a.electionTimeout())
	}
	a.advanceCommit(n) // a cluster of one commits at once
}

// checkQuorum: a leader that has not heard from a majority since the last
// check steps down.
func (a *Algorithm) checkQuorum(n *core.Node) {
	if roleOf.Get(n) != leader {
		quorum.Stop(n)
		return
	}
	if len(acked.Get(n))+1 < a.majority(n) {
		a.stepDown(n, currentTerm.Get(n))
		setLeader(n, core.NoNode)
		return
	}
	acked.Set(n, map[core.NodeID]bool{})
}

// ── Log replication (§5.3) ───────────────────────────────────────────────────

func (a *Algorithm) broadcastAppendEntries(n *core.Node) {
	if roleOf.Get(n) != leader {
		heartbeat.Stop(n)
		return
	}
	for _, id := range a.others(n) {
		a.sendAppendEntries(n, id)
	}
}

func (a *Algorithm) sendAppendEntries(n *core.Node, to core.NodeID) {
	l := log.Get(n)
	next := nextIndex.Get(n)[to]
	if next < 1 {
		next = 1
	}
	prev := next - 1
	entries := append([]Entry(nil), l[prev:]...)
	n.Send(to, AppendEntries{Term: currentTerm.Get(n), Leader: n.ID(), PrevLogIndex: prev,
		PrevLogTerm: termAt(l, prev), Entries: entries, LeaderCommit: commitIndex.Get(n)})
}

func (a *Algorithm) onAppendEntries(n *core.Node, from core.NodeID, m AppendEntries) {
	if m.PrevLogIndex < 0 || m.LeaderCommit < 0 {
		return // malformed: no correct leader sends it
	}
	if m.Term < currentTerm.Get(n) {
		n.Send(from, AppendEntriesReply{Term: currentTerm.Get(n), Success: false})
		return
	}
	// A current leader: become (or stay) its follower.
	a.stepDown(n, m.Term)
	a.resetElectionTimer(n)
	setLeader(n, m.Leader)
	heardAt.Set(n, n.Now())

	l := log.Get(n)
	if m.PrevLogIndex > len(l) || termAt(l, m.PrevLogIndex) != m.PrevLogTerm {
		// The log does not contain an entry at PrevLogIndex with
		// PrevLogTerm: hint where to retry.
		hint := len(l)
		if m.PrevLogIndex-1 < hint {
			hint = m.PrevLogIndex - 1
		}
		n.Send(from, AppendEntriesReply{Term: currentTerm.Get(n), Success: false, Match: hint})
		return
	}
	// Delete a conflicting entry and all that follow it; append the new
	// entries not already in the log.
	changed := false
	for i, e := range m.Entries {
		idx := m.PrevLogIndex + 1 + i
		if idx <= len(l) {
			if l[idx-1].Term == e.Term {
				continue
			}
			l = append([]Entry(nil), l[:idx-1]...)
			changed = true
		}
		l = append(l, e)
		changed = true
	}
	if changed {
		log.Set(n, l)
	}
	match := m.PrevLogIndex + len(m.Entries)
	if m.LeaderCommit > commitIndex.Get(n) {
		c := m.LeaderCommit
		if match < c {
			c = match
		}
		if c > commitIndex.Get(n) {
			commitIndex.Set(n, c)
			apply(n)
		}
	}
	n.Send(from, AppendEntriesReply{Term: currentTerm.Get(n), Success: true, Match: match})
}

func (a *Algorithm) onAppendEntriesReply(n *core.Node, from core.NodeID, m AppendEntriesReply) {
	if m.Term > currentTerm.Get(n) {
		a.stepDown(n, m.Term)
		return
	}
	if roleOf.Get(n) != leader || m.Term != currentTerm.Get(n) {
		return
	}
	if m.Match < 0 || m.Match > len(log.Get(n)) {
		return // malformed: no correct follower sends it
	}
	acked.Get(n)[from] = true
	if m.Success {
		if m.Match > matchIndex.Get(n)[from] {
			matchIndex.Get(n)[from] = m.Match
		}
		if m.Match+1 > nextIndex.Get(n)[from] {
			nextIndex.Get(n)[from] = m.Match + 1
		}
		a.advanceCommit(n)
		return
	}
	// Decrement nextIndex (at most to the follower's hint) and retry.
	next := nextIndex.Get(n)[from] - 1
	if m.Match+1 < next {
		next = m.Match + 1
	}
	if next < 1 {
		next = 1
	}
	nextIndex.Get(n)[from] = next
	a.sendAppendEntries(n, from)
}

// advanceCommit: commitIndex = N for the largest N such that a majority has
// matchIndex >= N and log[N].term == currentTerm (§5.3, §5.4.2).
func (a *Algorithm) advanceCommit(n *core.Node) {
	l := log.Get(n)
	for idx := len(l); idx > commitIndex.Get(n); idx-- {
		if l[idx-1].Term != currentTerm.Get(n) {
			break
		}
		count := 1 // the leader itself
		for _, mi := range matchIndex.Get(n) {
			if mi >= idx {
				count++
			}
		}
		if count >= a.majority(n) {
			commitIndex.Set(n, idx)
			apply(n)
			return
		}
	}
}

// apply applies the newly committed entries to the state machine: their
// values are output, in log order.
func apply(n *core.Node) {
	l := log.Get(n)
	for la := lastApplied.Get(n); la < commitIndex.Get(n); la++ {
		if e := l[la]; !e.NoOp {
			outputs.Commit.Emit(n, e.Value)
		}
		lastApplied.Set(n, la+1)
	}
}

// ── Client ───────────────────────────────────────────────────────────────────

// submit (the Initiator) sends the values not yet committed to the leader
// it knows, or appends them itself if it is the leader.
func (a *Algorithm) submit(n *core.Node) {
	pending := a.pending(n)
	if len(pending) == 0 {
		retry.Stop(n)
		return
	}
	for _, v := range pending {
		if roleOf.Get(n) == leader {
			a.onClientRequest(n, v)
		} else if l := leaderID.Get(n); l != core.NoNode {
			n.Send(l, ClientRequest{Value: v})
		}
	}
}

// pending returns the values not yet applied at this server.
func (a *Algorithm) pending(n *core.Node) []any {
	done := map[string]bool{}
	l := log.Get(n)
	for i := 0; i < lastApplied.Get(n) && i < len(l); i++ {
		if !l[i].NoOp {
			done[key(l[i].Value)] = true
		}
	}
	var out []any
	for _, v := range a.Values {
		if !done[key(v)] {
			out = append(out, v)
		}
	}
	return out
}

// onClientRequest: a leader appends a value not already in its log.
func (a *Algorithm) onClientRequest(n *core.Node, v any) {
	if roleOf.Get(n) != leader {
		return
	}
	l := log.Get(n)
	for _, e := range l {
		if !e.NoOp && key(e.Value) == key(v) {
			return
		}
	}
	log.Set(n, append(l, Entry{Term: currentTerm.Get(n), Value: v}))
	for _, id := range a.others(n) {
		a.sendAppendEntries(n, id)
	}
	a.advanceCommit(n)
}

func key(v any) string { return fmt.Sprintf("%T:%v", v, v) }

// ── Oracles ──────────────────────────────────────────────────────────────────

// Committed returns the values node id applied, in order.
func Committed(sim *core.Simulator, id core.NodeID) []any { return outputs.Commit.Values(sim, id) }

// CurrentLeader returns the leader node id recognises in its state (core.NoNode if
// none): a white-box oracle, to check the outputs against the state.
func CurrentLeader(sim *core.Simulator, id core.NodeID) core.NodeID {
	return leaderID.Get(sim.Inspect(id))
}

// LeaderID returns the first live node, in the given order, that recognises
// itself as leader in its output (outputs.Leader).
func LeaderID(sim *core.Simulator, ids []core.NodeID) core.NodeID {
	last := outputs.Leader.Last(sim)
	for _, id := range ids {
		if l, ok := last[id]; !sim.IsCrashed(id) && ok && l == id {
			return id
		}
	}
	return core.NoNode
}

// HasLeader reports whether some live node recognises itself as leader.
func HasLeader(sim *core.Simulator, ids []core.NodeID) bool { return LeaderID(sim, ids) != core.NoNode }

// Term returns node id's current term.
func Term(sim *core.Simulator, id core.NodeID) int64 { return currentTerm.Get(sim.Inspect(id)) }

// Log returns node id's log.
func Log(sim *core.Simulator, id core.NodeID) []Entry { return log.Get(sim.Inspect(id)) }

// AllCommitted reports whether every correct node applied every value.
func AllCommitted(sim *core.Simulator, ids []core.NodeID, values []any) bool {
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		have := map[string]bool{}
		for _, v := range Committed(sim, id) {
			have[key(v)] = true
		}
		for _, v := range values {
			if !have[key(v)] {
				return false
			}
		}
	}
	return true
}

// Done is a stop condition for SimConfig.StopWhen: every correct node of ids
// applied every value. (Raft servers never stop by themselves: the leader
// keeps sending heartbeats.)
func Done(ids []core.NodeID, values []any) func(*core.Simulator) bool {
	return func(sim *core.Simulator) bool { return AllCommitted(sim, ids, values) }
}
