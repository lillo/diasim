package core

// Algorithm is the code a node runs. The simulator calls one handler at a
// time per node; a handler reads and updates the node's state and records
// sends and timers on the node, which the simulator carries out when the
// handler returns.
//
// OnStart   – called once when a node is initialised, and again after it
// recovers from a crash (clean restart: empty state, no timers).
// OnMessage – called when a message is delivered to a node.
// OnTick    – called when a timer fires on a node.
type Algorithm interface {
	OnStart(n *Node)
	OnMessage(n *Node, msg Message)
	OnTick(n *Node)
}
