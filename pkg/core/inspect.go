package core

// What the simulator knows about the nodes, for the oracles that check a run
// and for the experiments; algorithms do not see it.

// NodeView is a read-only view of a node's state after (or during) a run.
// State variables are read with the same variables the algorithm uses:
//
//	term.Get(sim.Inspect(id))
type NodeView struct{ n *Node }

// Inspect returns a read-only view of node id (empty if there is no such
// node).
func (s *Simulator) Inspect(id NodeID) NodeView { return NodeView{s.node(id)} }

// ID returns the node's identifier (NoNode if there is no such node).
func (v NodeView) ID() NodeID {
	if v.n == nil {
		return NoNode
	}
	return v.n.id
}

// Exists reports whether the view refers to a node of the simulation.
func (v NodeView) Exists() bool { return v.n != nil }

func (v NodeView) lookup(slot int32) (any, bool) {
	if v.n == nil {
		return nil, false
	}
	return v.n.lookup(slot)
}

func (v NodeView) lookupStable(slot int32) (any, bool) {
	if v.n == nil {
		return nil, false
	}
	return v.n.lookupStable(slot)
}

// IsCrashed reports whether node id is crashed now.
func (s *Simulator) IsCrashed(id NodeID) bool {
	n := s.node(id)
	return n != nil && n.crashed
}

// IsByzantine reports whether node id is Byzantine.
func (s *Simulator) IsByzantine(id NodeID) bool {
	n := s.node(id)
	return n != nil && n.byzantine
}

// IsCorrect reports whether node id is correct: it never crashed and was
// never Byzantine during the run. It is the "correct process" of the
// literature, as the specifications of crash-stop algorithms use it.
func (s *Simulator) IsCorrect(id NodeID) bool {
	n := s.node(id)
	return n != nil && !n.faulty
}

// IsUp reports whether node id is up now: not crashed, and not Byzantine.
// Read after the run, it is a node that stays up in the end, which is what
// the specifications of crash-recovery algorithms constrain ("every node
// that eventually stays up delivers").
func (s *Simulator) IsUp(id NodeID) bool {
	n := s.node(id)
	return n != nil && !n.crashed && !n.byzantine
}

// RestartCount returns how many times node id has recovered from a crash.
func (s *Simulator) RestartCount(id NodeID) uint64 {
	if n := s.node(id); n != nil {
		return n.restartCount
	}
	return 0
}
