package core

import (
	"container/heap"
	"fmt"
)

type eventType string

const (
	evMessage     eventType = "MESSAGE"
	evTick        eventType = "TICK"
	evStart       eventType = "START"
	evCrash       eventType = "NODE_CRASH"
	evLinkFail    eventType = "LINK_FAIL"
	evLinkRecover eventType = "LINK_RECOVER"
	evNodeRecover eventType = "NODE_RECOVER"
	evMark        eventType = "MARK"
	evCorrupt     eventType = "CORRUPT" // a delayed corruption becomes effective
)

// event is an entry of the event queue. Simultaneous events are processed
// in a canonical order:
//
//  1. events scheduled by the simulator itself (start, scheduled and random
//     failures and recoveries), in the order the simulator created them;
//  2. events created by nodes (messages and timers), the ones created
//     earlier first (CreatedAt); among those created at the same instant,
//     by creating node (Origin, in ID order: the order of SimConfig.Nodes)
//     and then in the order that node
//     created them (SeqNum).
//
// These fields are set before the event is queued and never change after:
// the queue keeps a copy of them (key).
type event struct {
	Time   int64
	Type   eventType
	NodeID NodeID

	// CreatedAt is the time of the commit that created the event; -1 for
	// events the simulator schedules itself.
	CreatedAt int64
	// Origin is the node whose commit created the event (NoNode for events
	// the simulator or the adversary schedules itself, which come first).
	Origin NodeID
	// SeqNum numbers the events of one origin: per node for node-created
	// events, globally for the simulator's own events.
	SeqNum int64

	// RestartCount, for timer events, is the restart count of the node when
	// the timer was set. If the node has restarted since, the timer was set
	// before a crash and is discarded instead of firing on the restarted node.
	RestartCount uint64
	// Timer and TimerGen, for the events of declared timers, are the name of
	// the timer and its generation when it was armed (see timerDue).
	Timer    string
	TimerGen uint64
	// Label is the label of a mark.
	Label string

	Msg *Message

	LinkFrom NodeID
	LinkTo   NodeID
}

func (e *event) Less(other *event) bool {
	if e.Time != other.Time {
		return e.Time < other.Time
	}
	if e.CreatedAt != other.CreatedAt {
		return e.CreatedAt < other.CreatedAt
	}
	if e.Origin != other.Origin {
		return e.Origin < other.Origin
	}
	return e.SeqNum < other.SeqNum
}

func (e *event) String() string {
	switch e.Type {
	case evMessage:
		return fmt.Sprintf("Event{t=%d, %s, node=%d, msg=%s, seq=%d}", e.Time, e.Type, e.NodeID, e.Msg, e.SeqNum)
	case evLinkFail, evLinkRecover:
		return fmt.Sprintf("Event{t=%d, %s, link=%d->%d, seq=%d}", e.Time, e.Type, e.LinkFrom, e.LinkTo, e.SeqNum)
	default:
		return fmt.Sprintf("Event{t=%d, %s, node=%d, seq=%d}", e.Time, e.Type, e.NodeID, e.SeqNum)
	}
}

// key is the position of an event in the canonical order: the fields that
// event.Less compares, by value. The queue keeps it next to the event, so
// that comparing two queued events reads only the queue, not the events,
// which are large and scattered in memory.
type key struct {
	time, createdAt, seq int64
	origin               NodeID
}

func (e *event) key() key {
	return key{time: e.Time, createdAt: e.CreatedAt, seq: e.SeqNum, origin: e.Origin}
}

// less is event.Less on keys.
func (k key) less(o key) bool {
	if k.time != o.time {
		return k.time < o.time
	}
	if k.createdAt != o.createdAt {
		return k.createdAt < o.createdAt
	}
	if k.origin != o.origin {
		return k.origin < o.origin
	}
	return k.seq < o.seq
}

// queued is an entry of the event queue.
type queued struct {
	key
	ev *event
}

// eventHeap is the queue as a binary heap of container/heap.
type eventHeap []queued

func (h eventHeap) Len() int           { return len(h) }
func (h eventHeap) Less(i, j int) bool { return h[i].less(h[j].key) }
func (h eventHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }

// Push and Pop implement heap.Interface, but the queue does not call them:
// it appends and truncates the slice itself and restores the heap with
// heap.Fix, so that an entry never goes through an interface value (which
// would allocate it).
func (h *eventHeap) Push(x any) { *h = append(*h, x.(queued)) }
func (h *eventHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

type eventQueue struct {
	h eventHeap
}

func newEventQueue() *eventQueue { return &eventQueue{} }

func (q *eventQueue) Push(e *event) {
	q.h = append(q.h, queued{key: e.key(), ev: e})
	heap.Fix(&q.h, len(q.h)-1)
}

func (q *eventQueue) Pop() *event {
	n := len(q.h) - 1
	if n < 0 {
		return nil
	}
	e := q.h[0].ev
	q.h[0] = q.h[n]
	q.h[n] = queued{} // drop the reference, for the garbage collector
	q.h = q.h[:n]
	if n > 0 {
		heap.Fix(&q.h, 0)
	}
	return e
}

// Peek returns the next event without removing it from the queue.
// Returns nil if the queue is empty.
func (q *eventQueue) Peek() *event {
	if len(q.h) == 0 {
		return nil
	}
	return q.h[0].ev
}

func (q *eventQueue) Len() int { return len(q.h) }
