package core

// Algorithm is the code a node runs. The simulator calls one handler at a
// time per node; a handler reads and updates the node's state and records
// sends and timers on the node, which the simulator carries out when the
// handler returns.
type Algorithm interface {
	// OnStart is called once when a node is initialised, and again after it
	// recovers from a crash (clean restart: empty state, no timers).
	OnStart(n *Node)
	// OnMessage is called when a message is delivered to a node.
	OnMessage(n *Node, msg Message)
	// OnTick is called when a timer of the node fires (Timer.Fired says
	// which).
	OnTick(n *Node)
}
