package core

import (
	"math"
	"sync"
)

// unboundedInbox is a thread-safe, unbounded queue of events.
// Senders never block — they append to the queue under a lock.
// The receiver drains the entire queue at once during barrier phase 1.
type unboundedInbox struct {
	mu    sync.Mutex
	items []*event
}

func newUnboundedInbox() *unboundedInbox {
	return &unboundedInbox{}
}

// send appends an event to the queue. Never blocks.
func (u *unboundedInbox) send(ev *event) {
	u.mu.Lock()
	u.items = append(u.items, ev)
	u.mu.Unlock()
}

// drainAll removes and returns all queued events. The caller owns the slice.
func (u *unboundedInbox) drainAll() []*event {
	u.mu.Lock()
	items := u.items
	u.items = nil
	u.mu.Unlock()
	return items
}

// LogicalProcess represents a single LP in the CMB parallel simulation.
// Each LP runs on its own goroutine, owns a local event queue, and
// communicates with other LPs exclusively through unbounded inbox queues.
// Synchronization with the coordinator happens via barrier channels.
type logicalProcess struct {
	id        NodeID
	node      *Node
	clock     int64
	algo      Algorithm
	delay     DelayModel
	topo      TopologyReader
	log       *Logger
	failed    map[[2]NodeID]bool
	lookahead map[NodeID]int64

	// localQueue holds events owned by this LP: timers, start events,
	// crash/recover events, and messages drained from inboxes.
	localQueue *eventQueue

	// inbox: one unbounded queue per incoming neighbor.
	// Other LPs deposit messages here; this LP drains them at the
	// start of each barrier cycle.
	inbox map[NodeID]*unboundedInbox

	// outbox: references to the inbox queues of neighboring LPs.
	// This LP sends generated messages into these queues (never blocks).
	outbox map[NodeID]*unboundedInbox

	// Barrier synchronization with the coordinator.
	startCh  <-chan struct{} // coordinator → LP: every LP finished the previous cycle
	reportCh chan<- lpReport // LP → coordinator: local LBTS contribution
	lbtsCh   <-chan int64    // coordinator → LP: computed global LBTS
	doneCh   chan<- struct{} // LP → coordinator: cycle processing complete

	// commit carries out the commit phase of this LP's node events.
	commit *committer

	// checkPayloads mirrors SimConfig.CheckPayloadIsolation.
	checkPayloads bool

	// maxTime mirrors SimConfig.MaxTime: events after it are never processed.
	maxTime int64

	// stepCount tracks how many events this LP processed (for global total).
	stepCount int

	// seq numbers the events this LP creates (messages and timers). With the
	// event's Origin it makes the order of simultaneous events deterministic
	// regardless of the order in which inboxes are drained.
	seq int64
}

func (lp *logicalProcess) nextSeq() int64 {
	lp.seq++
	return lp.seq
}

// lpReport is sent by each LP to the coordinator at the start of every
// barrier cycle. It carries the LP's contribution to the LBTS computation.
type lpReport struct {
	nodeID   NodeID
	value    int64 // min(next event timestamp) + min(lookahead), or maxInt64 if idle
	finished bool  // true when LP has no events and inbox is empty
}

// newLogicalProcess creates a new LP for the given node.
func newLogicalProcess(
	id NodeID,
	node *Node,
	algo Algorithm,
	delay DelayModel,
	topo TopologyReader,
	log *Logger,
	lookahead map[NodeID]int64,
) *logicalProcess {
	lp := &logicalProcess{
		id:         id,
		node:       node,
		algo:       algo,
		delay:      delay,
		topo:       topo,
		log:        log,
		failed:     make(map[[2]NodeID]bool),
		lookahead:  lookahead,
		localQueue: newEventQueue(),
		inbox:      make(map[NodeID]*unboundedInbox),
		outbox:     make(map[NodeID]*unboundedInbox),
	}
	lp.commit = &committer{log: log, topo: topo, delay: delay, failed: lp.failed, schedule: lp.schedule}
	return lp
}

// run is the main loop executed by each LP goroutine.
// It follows the CMB barrier-synchronization protocol:
//
//  1. Drain inbox — collect messages deposited by other LPs in the previous cycle.
//  2. Report — send local LBTS contribution (Ni + LAi) to the coordinator.
//  3. Wait — receive the global LBTS from the coordinator.
//  4. Process — execute all local events with timestamp ≤ LBTS.
//  5. Signal — notify the coordinator that this cycle is complete.
//
// The loop terminates when the coordinator broadcasts a termination signal
// (LBTS == math.MaxInt64), meaning all LPs have no more events.
func (lp *logicalProcess) run(wg *sync.WaitGroup) {
	defer wg.Done()

	for {
		// ── Phase 0: wait until every LP has finished the previous cycle ──
		// Without this barrier an LP that finishes early would drain its
		// inbox while slower LPs are still depositing messages: those
		// messages would be missing from this cycle's LBTS and could arrive
		// after the LP has already advanced past their timestamp.
		<-lp.startCh

		// ── Phase 1: drain inbox ──────────────────────────────────
		// Read all messages deposited by other LPs during the
		// previous cycle and insert them into the local queue.
		lp.drainInbox()

		// ── Phase 2: report to coordinator ────────────────────────
		// Compute this LP's contribution to the global LBTS.
		// If the LP has pending events, the contribution is
		// Ni + min_lookahead, where Ni is the timestamp of the
		// next event. If the LP is idle, it reports maxInt64.
		ni := lp.nextEventTime()
		finished := ni == math.MaxInt64
		value := int64(math.MaxInt64)
		if !finished {
			value = ni + lp.minLookahead()
		}
		lp.reportCh <- lpReport{
			nodeID:   lp.id,
			value:    value,
			finished: finished,
		}

		// ── Phase 3: receive global LBTS ──────────────────────────
		lbts := <-lp.lbtsCh
		if lbts == math.MaxInt64 {
			// Termination signal: all LPs are idle.
			return
		}

		// ── Phase 4: process safe events ──────────────────────────
		// Process all events whose timestamp is ≤ LBTS. These are
		// guaranteed to be safe: no future message from any LP can
		// have a timestamp ≤ LBTS because delay ≥ lookahead > 0.
		for lp.localQueue.Len() > 0 && lp.localQueue.Peek().Time <= lbts && !lp.beyondHorizon(lp.localQueue.Peek().Time) {
			ev := lp.localQueue.Pop()
			lp.clock = ev.Time
			lp.stepCount++
			lp.processEvent(ev)
		}

		// ── Phase 5: signal cycle complete ────────────────────────
		lp.doneCh <- struct{}{}
	}
}

// drainInbox reads all available messages from every inbox channel
// (non-blocking) and pushes them into the local event queue.
func (lp *logicalProcess) drainInbox() {
	for _, ub := range lp.inbox {
		for _, ev := range ub.drainAll() {
			lp.localQueue.Push(ev)
		}
	}
}

// nextEventTime returns the timestamp of the next event in the local queue,
// or math.MaxInt64 if the queue is empty.
// Events after the horizon (SimConfig.MaxTime) count as no event.
func (lp *logicalProcess) nextEventTime() int64 {
	if lp.localQueue.Len() == 0 || lp.beyondHorizon(lp.localQueue.Peek().Time) {
		return math.MaxInt64
	}
	return lp.localQueue.Peek().Time
}

func (lp *logicalProcess) beyondHorizon(t int64) bool {
	return lp.maxTime > 0 && t > lp.maxTime
}

// minLookahead returns the minimum lookahead across all outgoing links
// of this LP. This is the tightest guarantee this LP can make about the
// timestamp of its future messages.
func (lp *logicalProcess) minLookahead() int64 {
	minLA := int64(math.MaxInt64)
	for _, la := range lp.lookahead {
		if la < minLA {
			minLA = la
		}
	}
	// If node has no outgoing links, use 1 as a safe default.
	if minLA == math.MaxInt64 {
		minLA = 1
	}
	return minLA
}

// processEvent runs one event of this LP. Node events go through the
// semantics shared with the sequential engine (runHandler, committer).
func (lp *logicalProcess) processEvent(ev *event) {
	switch ev.Type {

	case evCrash:
		lp.node.setStatus(StatusCrashed)
		lp.log.nodeCrash(lp.clock, lp.id)

	case evNodeRecover:
		// Recovering a node that is not crashed is a no-op.
		if lp.node.status != StatusCrashed {
			return
		}
		lp.log.nodeRecover(lp.clock, lp.id)
		actions := restartNode(lp.algo, lp.node)
		lp.commit.commitNodeEvent(lp.clock, lp.node, evStart, nil, actions, "")

	case evLinkFail:
		lp.failed[[2]NodeID{ev.LinkFrom, ev.LinkTo}] = true
		lp.log.linkFail(lp.clock, ev.LinkFrom, ev.LinkTo)

	case evLinkRecover:
		delete(lp.failed, [2]NodeID{ev.LinkFrom, ev.LinkTo})
		lp.log.linkRecover(lp.clock, ev.LinkFrom, ev.LinkTo)

	case evStart, evMessage, evTick:
		actions, discarded := runHandler(lp.algo, lp.node, ev, lp.checkPayloads, lp.log)
		lp.commit.commitNodeEvent(lp.clock, lp.node, ev.Type, ev.Msg, actions, discarded)
	}
}

// schedule routes an event created by this LP's commit: a message goes to
// the inbox of the destination LP, which drains it at the next barrier
// cycle; a timer goes to the local queue. Events are numbered per LP and
// carry their origin, which makes the order of simultaneous events
// deterministic regardless of the order in which inboxes are drained.
func (lp *logicalProcess) schedule(ev *event) {
	ev.SeqNum = lp.nextSeq()
	ev.Origin = lp.id
	if ev.Type == evMessage {
		if ub, ok := lp.outbox[ev.NodeID]; ok {
			ub.send(ev)
		}
		return
	}
	lp.localQueue.Push(ev)
}
