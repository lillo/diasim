package core

import (
	"container/heap"
	"fmt"
	"math"
)

// later is t + d, or the largest time if the sum overflows: a delay too
// large to represent means "not before the end of time", never a time in
// the past.
func later(t, d int64) int64 {
	if d > math.MaxInt64-t {
		return math.MaxInt64
	}
	return t + d
}

// eventType is the kind of an event.
type eventType uint8

const (
	evMessage eventType = iota + 1
	evTick
	evStart
	evCrash
	evLinkFail
	evLinkRecover
	evNodeRecover
	evMark
	evCorrupt // a delayed corruption becomes effective
)

// eventNames are the names of the kinds of events in the trace (SCHEDULE
// records) and in a decision record.
var eventNames = [...]string{
	evMessage: "MESSAGE", evTick: "TICK", evStart: "START", evCrash: "NODE_CRASH",
	evLinkFail: "LINK_FAIL", evLinkRecover: "LINK_RECOVER", evNodeRecover: "NODE_RECOVER",
	evMark: "MARK", evCorrupt: "CORRUPT",
}

func (t eventType) String() string {
	if int(t) < len(eventNames) && eventNames[t] != "" {
		return eventNames[t]
	}
	return "UNKNOWN"
}

// parseEventType returns the kind of event with the given name (0 if none).
func parseEventType(name string) eventType {
	for t, n := range eventNames {
		if n == name && n != "" {
			return eventType(t)
		}
	}
	return 0
}

// event is an entry of the event queue. Simultaneous events are processed
// in a canonical order:
//
//  1. events scheduled by the simulator itself (start, scheduled and random
//     failures and recoveries), in the order the simulator created them;
//  2. events created by nodes (messages and timers), the ones created
//     earlier first (CreatedAt); among those created at the same instant,
//     by creating node (Origin, in ID order: the order of SimConfig.Nodes)
//     and then in the order that node created them (SeqNum).
//
// These fields are set before the event is queued and never change after:
// the queue keeps a copy of them (key).
//
// An event is small, since a run has millions of them in flight: the
// fields only some kinds of events need are in extra, which the others
// leave nil; and a message event holds its Message in the same allocation
// (newMessageEvent).
type event struct {
	Time int64
	// CreatedAt is the time of the commit that created the event; -1 for
	// events the simulator schedules itself.
	CreatedAt int64
	// SeqNum numbers the events of one origin: per node for node-created
	// events, globally for the simulator's own events.
	SeqNum int64
	// Origin is the node whose commit created the event (NoNode for events
	// the simulator or the adversary schedules itself, which come first).
	Origin NodeID
	NodeID NodeID
	Msg    *Message    // evMessage
	extra  *eventExtra // evTick, evMark, evLinkFail, evLinkRecover
	Type   eventType
}

// eventExtra holds the fields of the events of timers, marks and links.
type eventExtra struct {
	// restartCount, for timer events, is the restart count of the node when
	// the timer was set. If the node has restarted since, the timer was set
	// before a crash and is discarded instead of firing on the restarted node.
	restartCount uint64
	// timer and timerGen, for the events of declared timers, are the name of
	// the timer and its generation when it was armed (see timerDue).
	timer    string
	timerGen uint64
	// label is the label of a mark.
	label string
	// linkFrom and linkTo are the ends of a link that fails or recovers.
	linkFrom, linkTo NodeID
}

func (e *event) restartCount() uint64 {
	if e.extra == nil {
		return 0
	}
	return e.extra.restartCount
}

func (e *event) timer() string {
	if e.extra == nil {
		return ""
	}
	return e.extra.timer
}

func (e *event) timerGen() uint64 {
	if e.extra == nil {
		return 0
	}
	return e.extra.timerGen
}

func (e *event) label() string {
	if e.extra == nil {
		return ""
	}
	return e.extra.label
}

func (e *event) linkFrom() NodeID {
	if e.extra == nil {
		return NoNode
	}
	return e.extra.linkFrom
}

func (e *event) linkTo() NodeID {
	if e.extra == nil {
		return NoNode
	}
	return e.extra.linkTo
}

// messageEvent is a message event and its message, allocated together.
type messageEvent struct {
	event
	msg Message
}

// newMessageEvent returns the event that delivers m to its receiver at time
// t.
func newMessageEvent(t int64, m Message) *event {
	me := &messageEvent{msg: m}
	me.event = event{Time: t, Type: evMessage, NodeID: m.To, Msg: &me.msg}
	return &me.event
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
		return fmt.Sprintf("Event{t=%d, %s, link=%d->%d, seq=%d}", e.Time, e.Type, e.linkFrom(), e.linkTo(), e.SeqNum)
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
