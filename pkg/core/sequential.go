package core

// The sequential engine: a single event queue ordered by (time, sequence
// number). Events are taken in batches of simultaneous events (at most
// SimConfig.BatchSize): every handler of the batch runs first (compute),
// then their effects are applied in order (commit).

type sideEffectKind string

const (
	sideEffectNodeCrash   sideEffectKind = "NODE_CRASH"
	sideEffectNodeRecover sideEffectKind = "NODE_RECOVER"
	sideEffectLinkFail    sideEffectKind = "LINK_FAIL"
	sideEffectLinkRecover sideEffectKind = "LINK_RECOVER"
)

type sideEffect struct {
	kind     sideEffectKind
	nodeID   NodeID
	linkFrom NodeID
	linkTo   NodeID
}

// computeResult is the outcome of the compute phase of one event.
type computeResult struct {
	eventTime  int64
	ev         *event // the node event (a recovery is committed as a start)
	node       *Node
	handled    handled
	sideEffect *sideEffect
	mark       string // the label of a mark
	corrupts   bool   // a delayed corruption of node corrupt becomes effective
	corrupt    NodeID
}

func (s *Simulator) runSequential() int {
	s.log.simStart(s.time, s.cfg.Nodes.Len())

	batchSize := s.cfg.BatchSize
	if batchSize < 1 {
		batchSize = 1
	}

	if s.adv != nil {
		s.adv.start()
	}

	results := make([]computeResult, 0, batchSize) // reused by every batch

	stopped := "" // why the run stopped early, if it did
	open := false // the events of instant s.time were processed, the instant is not closed yet
	for {
		// After each instant: the adversary's adaptive decisions (and the
		// changes of node status it decided during the instant), then the
		// stop conditions, unless the run is over anyway.
		if open && (s.queue.Len() == 0 || s.queue.Peek().Time > s.time) {
			open = false
			if s.adv != nil {
				s.adv.closeInstant()
			}
			if s.stopChecks() && s.queue.Len() > 0 && !s.beyondHorizon(s.queue.Peek().Time) {
				if stopped = s.shouldStop(); stopped != "" {
					break
				}
			}
		}
		if s.queue.Len() == 0 {
			break
		}
		if s.beyondHorizon(s.queue.Peek().Time) {
			s.ended = "max time"
			break
		}
		if s.replay != nil && s.replay.diverged {
			stopped = "divergence from the replayed run"
			break
		}
		if !open {
			// A new instant: everything that happens in it sees its time.
			open = true
			s.time = s.queue.Peek().Time
			if s.adv != nil {
				s.adv.openInstant()
			}
		}

		results = results[:0]
		s.hd.newBatch()
		for i := 0; i < batchSize && s.queue.Len() > 0; i++ {
			next := s.queue.Peek()
			if next.Time != s.time || (i > 0 && changesStatus(next)) {
				break
			}
			ev := s.queue.Pop()
			s.steps++
			result := s.compute(ev)
			result.eventTime = ev.Time
			results = append(results, result)
			if changesStatus(ev) {
				break
			}
		}

		for _, result := range results {
			s.commitResult(result)
		}
	}

	s.endReplay()
	if stopped != "" {
		s.ended = "stopped: " + stopped
	}
	s.log.simEnd(s.time, s.steps, stopped)
	return s.steps
}

// changesStatus reports whether an event crashes, recovers or corrupts a
// node. Such an event is a batch of its own: the handlers computed after it
// must see the node's new status, as they would one event at a time.
func changesStatus(ev *event) bool {
	return ev.Type == evCrash || ev.Type == evNodeRecover || ev.Type == evCorrupt
}

// beyondHorizon reports whether an event at time t is after SimConfig.MaxTime.
func (s *Simulator) beyondHorizon(t int64) bool {
	return s.cfg.MaxTime > 0 && t > s.cfg.MaxTime
}

func (s *Simulator) compute(ev *event) computeResult {
	switch ev.Type {

	case evCrash:
		return computeResult{
			sideEffect: &sideEffect{kind: sideEffectNodeCrash, nodeID: ev.NodeID},
		}

	case evNodeRecover:
		n := s.node(ev.NodeID)
		// Recovering a node that is not crashed is a no-op.
		if n == nil || !n.crashed {
			return computeResult{}
		}
		return computeResult{
			ev:         &event{Time: ev.Time, Type: evStart, NodeID: ev.NodeID},
			node:       n,
			handled:    s.hd.restart(n, ev.Time),
			sideEffect: &sideEffect{kind: sideEffectNodeRecover, nodeID: ev.NodeID},
		}

	case evMark:
		return computeResult{mark: ev.label()}

	case evCorrupt:
		return computeResult{corrupts: true, corrupt: ev.NodeID}

	case evLinkFail:
		return computeResult{
			sideEffect: &sideEffect{kind: sideEffectLinkFail, linkFrom: ev.linkFrom(), linkTo: ev.linkTo()},
		}

	case evLinkRecover:
		return computeResult{
			sideEffect: &sideEffect{kind: sideEffectLinkRecover, linkFrom: ev.linkFrom(), linkTo: ev.linkTo()},
		}

	case evStart, evMessage, evTick:
		n := s.node(ev.NodeID)
		if n == nil {
			return computeResult{}
		}
		h := s.hd.run(n, ev)
		return computeResult{ev: ev, node: n, handled: h}
	}

	return computeResult{}
}

func (s *Simulator) commitResult(result computeResult) {
	t := result.eventTime

	if se := result.sideEffect; se != nil {
		switch se.kind {
		case sideEffectNodeCrash:
			if n := s.node(se.nodeID); n != nil {
				n.crashed = true
				s.log.nodeCrash(t, se.nodeID)
			}
		case sideEffectNodeRecover:
			if n := s.node(se.nodeID); n != nil {
				n.crashed = false
				s.log.nodeRecover(t, se.nodeID)
			}
		case sideEffectLinkFail:
			s.failed[[2]NodeID{se.linkFrom, se.linkTo}] = true
			s.log.linkFail(t, se.linkFrom, se.linkTo)
		case sideEffectLinkRecover:
			delete(s.failed, [2]NodeID{se.linkFrom, se.linkTo})
			s.log.linkRecover(t, se.linkFrom, se.linkTo)
		}
	}

	if result.mark != "" {
		s.log.mark(t, result.mark)
	}
	if result.corrupts && s.adv != nil {
		s.adv.corruptNow(result.corrupt)
	}
	// No node changes status between the compute and the commit of its
	// event: such changes are batches of their own (changesStatus), and the
	// adversary's take effect between instants.
	if n := result.node; n != nil {
		s.commit.commitNodeEvent(t, n, result.ev, result.handled)
	}
}
