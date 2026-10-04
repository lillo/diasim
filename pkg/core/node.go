package core

type NodeStatus string

const (
	StatusAlive     NodeStatus = "ALIVE"
	StatusCrashed   NodeStatus = "CRASHED"
	StatusByzantine NodeStatus = "BYZANTINE"
)

type Node struct {
	id        NodeID
	status    NodeStatus
	byzantine bool // true if this node is Byzantine (persists through crashes/recovers)
	// restartCount counts the recoveries of this node. A timer remembers the
	// restart count of the node when it was set, and is discarded if the
	// node has restarted since (in the crash-recovery literature this counter
	// is called the incarnation, epoch or generation number).
	restartCount uint64
	// eventSeq numbers the events this node's commits create (never reset).
	eventSeq int64
	state    map[string]any
	topology TopologyReader
	runtime  actionBuffer
}

func newNode(id NodeID, topo TopologyReader, buf actionBuffer) *Node {
	return &Node{
		id:       id,
		status:   StatusAlive,
		state:    make(map[string]any),
		topology: topo,
		runtime:  buf,
	}
}

func (n *Node) ID() NodeID { return n.id }

func (n *Node) Status() NodeStatus { return n.status }

func (n *Node) setStatus(s NodeStatus) { n.status = s }

// RestartCount returns how many times the node has recovered from a crash.
func (n *Node) RestartCount() uint64 { return n.restartCount }

// restart is a clean restart after a crash: the node is alive again, its
// state is cleared, and the timers it set before the crash become stale.
func (n *Node) restart() {
	n.status = StatusAlive
	n.restartCount++
	n.resetState()
}

func (n *Node) IsByzantine() bool { return n.byzantine }

func (n *Node) setByzantine(b bool) { n.byzantine = b }

func (n *Node) Neighbors() []NodeID { return n.topology.Neighbors(n.id) }

func (n *Node) IsNeighbor(to NodeID) bool { return n.topology.HasEdge(n.id, to) }

func (n *Node) Get(key string) (any, bool) {
	v, ok := n.state[key]
	return v, ok
}

func (n *Node) Set(key string, value any) { n.state[key] = value }

func (n *Node) resetState() { n.state = make(map[string]any) }

// Send records the intention to send payload to a neighbor. The payload must
// be treated as immutable from now on, by the sender and by the receivers:
// slices and maps inside it must not be modified in place (copy them before
// sending, or build a new value). SimConfig.CheckPayloadIsolation detects
// violations.
func (n *Node) Send(to NodeID, payload any) {
	n.runtime.AddAction(Action{
		Type:    ActionSend,
		SendTo:  to,
		Payload: payload,
	})
}

func (n *Node) SetTimer(delay int64) {
	if delay < 1 {
		delay = 1
	}
	n.runtime.AddAction(Action{
		Type:  ActionSetTimer,
		Delay: delay,
	})
}

type TopologyReader interface {
	Neighbors(id NodeID) []NodeID
	HasEdge(from, to NodeID) bool
}

type actionBuffer interface {
	AddAction(a Action)
}
