package core

import "iter"

// Node is the view an algorithm has of the node it runs on. A handler reads
// and updates the node's state (Var), and records sends and timers, which
// the simulator carries out when the handler returns.
//
// A node knows only what a real node would know: its identity, its
// neighbours, its own state and the time. Whether it is crashed or
// Byzantine is known to the simulator (Simulator.IsCrashed, IsByzantine,
// IsCorrect), not to the algorithm.
type Node struct {
	id        NodeID
	name      string
	nodes     Nodes // the run's nodes, for NameOf
	crashed   bool
	byzantine bool // persists through crashes and recoveries
	// restartCount counts the recoveries of this node. A timer remembers the
	// restart count of the node when it was set, and is discarded if the
	// node has restarted since (in the crash-recovery literature this counter
	// is called the incarnation, epoch or generation number).
	restartCount uint64
	// eventSeq numbers the events this node's commits create (never reset).
	eventSeq int64
	// events counts the node events this node has handled (never reset):
	// it attributes trace records to the event that caused them.
	events int64
	// sent counts the messages this node has sent (never reset): message IDs.
	sent int64
	// linkSent counts the messages sent on each outgoing link that reached
	// the network (never reset): the key of their delays.
	linkSent map[NodeID]int64
	state    map[string]any
	stable   map[string]any // stable storage: survives crashes (NewStableVar)
	timers   map[string]*timerState
	topology TopologyReader
	runtime  actionBuffer
	// now is the time of the event being handled.
	now int64
	// fired is the name of the declared timer whose OnTick is running.
	fired string
	// rnd holds the node's random streams (streams.go).
	rnd nodeStreams

	// emissions and violations are what the node has declared (never
	// reset); emitted remembers the Once outputs already emitted;
	// stopRequested is cleared by a restart.
	emissions     []Emission
	violations    []Violation
	emitted       map[string]bool
	stopRequested bool
}

func newNode(id NodeID, nodes Nodes, topo TopologyReader, buf actionBuffer) *Node {
	return &Node{
		id:       id,
		name:     nodes.Name(id),
		nodes:    nodes,
		state:    make(map[string]any),
		topology: topo,
		runtime:  buf,
	}
}

// ID returns the node's identifier.
func (n *Node) ID() NodeID { return n.id }

// Name returns the node's name (see Nodes), for notes and debugging.
func (n *Node) Name() string { return n.name }

// NameOf returns the name of node id, for notes and debugging:
// n.Note("copy from %s", n.NameOf(m.From)).
func (n *Node) NameOf(id NodeID) string { return n.nodes.Name(id) }

// Neighbors returns the nodes this node can send messages to, in the order
// of the topology: for nb := range n.Neighbors() { ... }.
func (n *Node) Neighbors() iter.Seq[NodeID] { return neighbors(n.topology, n.id) }

// neighbors iterates over the neighbours of id in topo.
func neighbors(topo TopologyReader, id NodeID) iter.Seq[NodeID] {
	return func(yield func(NodeID) bool) {
		for i := range topo.Degree(id) {
			if !yield(topo.Neighbor(id, i)) {
				return
			}
		}
	}
}

// Degree returns the number of the node's neighbours.
func (n *Node) Degree() int { return n.topology.Degree(n.id) }

// IsNeighbor reports whether this node can send messages to id.
func (n *Node) IsNeighbor(id NodeID) bool { return n.topology.HasEdge(n.id, id) }

// Now returns the simulation time of the event being handled. It is an
// ideal clock, the same for every node (a node of an asynchronous system
// would not have it; use it for timeouts, measures and debugging).
func (n *Node) Now() int64 { return n.now }

// restart is a clean restart after a crash: the node is alive again, its
// state and timers are cleared (stable storage is kept), and the timers it
// set before the crash become stale.
func (n *Node) restart() {
	n.crashed = false
	n.restartCount++
	n.state = make(map[string]any)
	n.timers = nil
	n.stopRequested = false
}

func (n *Node) lookup(key string) (any, bool) {
	v, ok := n.state[key]
	return v, ok
}

func (n *Node) lookupStable(key string) (any, bool) {
	v, ok := n.stable[key]
	return v, ok
}

// Send sends payload to a neighbour. The payload must be treated as
// immutable from now on, by the sender and by the receivers: slices and
// maps inside it must not be modified in place (copy them before sending,
// or build a new value). SimConfig.CheckPayloadIsolation detects violations.
func (n *Node) Send(to NodeID, payload any) {
	n.runtime.AddAction(Action{
		typ:     ActionSend,
		to:      to,
		payload: payload,
	})
}

// Broadcast sends payload to every neighbour except the ones listed, in
// neighbour order: n.Broadcast(p) sends to all neighbours,
// n.Broadcast(p, msg.From) to all but the sender of msg.
func (n *Node) Broadcast(payload any, except ...NodeID) {
	for i := range n.topology.Degree(n.id) {
		if nb := n.topology.Neighbor(n.id, i); !containsID(except, nb) {
			n.Send(nb, payload)
		}
	}
}

// Multicast sends payload to each of the listed nodes, in the order given:
// n.Multicast(p, quorum...).
func (n *Node) Multicast(payload any, to ...NodeID) {
	for _, id := range to {
		n.Send(id, payload)
	}
}

func containsID(ids []NodeID, id NodeID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// SetTimer sets an anonymous timer: OnTick runs after delay (at least 1).
// Declared timers (NewTimer) can be told apart in OnTick, reset and
// stopped; SetTimer is the simplest form, for algorithms with one timer.
func (n *Node) SetTimer(delay int64) {
	if delay < 1 {
		delay = 1
	}
	n.runtime.AddAction(Action{
		typ:   ActionSetTimer,
		delay: delay,
	})
}

// TopologyReader is the network topology as the simulator sees it: who can
// send to whom. Neighbours are read by index, so that a topology need not
// materialize its links (a full mesh can compute them) and reading them
// allocates nothing.
type TopologyReader interface {
	// Degree is the number of id's neighbours.
	Degree(id NodeID) int
	// Neighbor is the i-th neighbour of id, 0 <= i < Degree(id), always in
	// the same order.
	Neighbor(id NodeID, i int) NodeID
	// HasEdge reports whether from can send to to.
	HasEdge(from, to NodeID) bool
}

type actionBuffer interface {
	AddAction(a Action)
}
