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
	evCrash       eventType = "CRASH"
	evLinkFail    eventType = "LINK_FAIL"
	evLinkRecover eventType = "LINK_RECOVER"
	evNodeRecover eventType = "NODE_RECOVER"
)

type event struct {
	Time   int64
	Type   eventType
	NodeID NodeID
	SeqNum int64

	// Origin is the node whose commit created the event ("" for events the
	// simulator schedules itself). In the sequential engine SeqNum alone is
	// unique; in the parallel engine each logical process numbers its own
	// events, and (SeqNum, Origin) makes the order total and deterministic.
	Origin NodeID

	// RestartCount, for timer events, is the restart count of the node when
	// the timer was set. If the node has restarted since, the timer was set
	// before a crash and is discarded instead of firing on the restarted node.
	RestartCount uint64

	Msg *Message

	LinkFrom NodeID
	LinkTo   NodeID
}

func (e *event) Less(other *event) bool {
	if e.Time != other.Time {
		return e.Time < other.Time
	}
	if e.SeqNum != other.SeqNum {
		return e.SeqNum < other.SeqNum
	}
	return e.Origin < other.Origin
}

func (e *event) String() string {
	switch e.Type {
	case evMessage:
		return fmt.Sprintf("Event{t=%d, %s, node=%s, msg=%s, seq=%d}", e.Time, e.Type, e.NodeID, e.Msg, e.SeqNum)
	case evLinkFail, evLinkRecover:
		return fmt.Sprintf("Event{t=%d, %s, link=%s->%s, seq=%d}", e.Time, e.Type, e.LinkFrom, e.LinkTo, e.SeqNum)
	default:
		return fmt.Sprintf("Event{t=%d, %s, node=%s, seq=%d}", e.Time, e.Type, e.NodeID, e.SeqNum)
	}
}

type eventHeap []*event

func (h eventHeap) Len() int           { return len(h) }
func (h eventHeap) Less(i, j int) bool { return h[i].Less(h[j]) }
func (h eventHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *eventHeap) Push(x any)        { *h = append(*h, x.(*event)) }
func (h *eventHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[:n-1]
	return x
}

type eventQueue struct {
	h *eventHeap
}

func newEventQueue() *eventQueue {
	h := &eventHeap{}
	heap.Init(h)
	return &eventQueue{h: h}
}

func (q *eventQueue) Push(e *event) { heap.Push(q.h, e) }

func (q *eventQueue) Pop() *event {
	if q.h.Len() == 0 {
		return nil
	}
	return heap.Pop(q.h).(*event)
}

// Peek returns the next event without removing it from the queue.
// Returns nil if the queue is empty.
func (q *eventQueue) Peek() *event {
	if q.h.Len() == 0 {
		return nil
	}
	return (*q.h)[0]
}

func (q *eventQueue) Len() int { return q.h.Len() }
