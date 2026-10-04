package core

// What the simulator knows about the nodes, for the oracles that check a run
// and for the experiments; algorithms do not see it.

// NodeView is a read-only view of a node's state after (or during) a run.
// State variables are read with the same keys the algorithm uses:
//
//	term.Get(sim.Inspect(id))
type NodeView struct{ n *Node }

// Inspect returns a read-only view of node id (empty if there is no such
// node).
func (s *Simulator) Inspect(id NodeID) NodeView { return NodeView{s.nodes[id]} }

// ID returns the node's identifier ("" if there is no such node).
func (v NodeView) ID() NodeID {
	if v.n == nil {
		return ""
	}
	return v.n.id
}

// Exists reports whether the view refers to a node of the simulation.
func (v NodeView) Exists() bool { return v.n != nil }

func (v NodeView) lookup(key string) (any, bool) {
	if v.n == nil {
		return nil, false
	}
	return v.n.lookup(key)
}

// Get returns the value of a state variable stored under a string key.
//
// Deprecated: use Key.Get(view).
func (v NodeView) Get(key string) (any, bool) { return v.lookup(key) }

// IsCrashed reports whether node id is crashed now.
func (s *Simulator) IsCrashed(id NodeID) bool {
	n := s.nodes[id]
	return n != nil && n.crashed
}

// IsByzantine reports whether node id is Byzantine.
func (s *Simulator) IsByzantine(id NodeID) bool {
	n := s.nodes[id]
	return n != nil && n.byzantine
}

// IsCorrect reports whether node id exists, is not crashed now and is not
// Byzantine: the nodes whose outputs the specifications constrain.
func (s *Simulator) IsCorrect(id NodeID) bool {
	n := s.nodes[id]
	return n != nil && !n.crashed && !n.byzantine
}

// RestartCount returns how many times node id has recovered from a crash.
func (s *Simulator) RestartCount(id NodeID) uint64 {
	if n := s.nodes[id]; n != nil {
		return n.restartCount
	}
	return 0
}
