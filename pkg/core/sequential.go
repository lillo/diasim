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
}

func (s *Simulator) runSequential() int {
	s.log.simStart(s.time, len(s.cfg.Nodes))

	batchSize := s.cfg.BatchSize
	if batchSize < 1 {
		batchSize = 1
	}

	stopped := "" // why the run stopped early, if it did
	for s.queue.Len() > 0 {
		if s.cfg.MaxSteps > 0 && s.steps >= s.cfg.MaxSteps {
			break
		}
		if s.beyondHorizon(s.queue.Peek().Time) {
			break
		}
		if s.replay != nil && s.replay.diverged.Load() {
			stopped = "divergence from the replayed run"
			break
		}
		// The stop conditions are evaluated after each instant.
		if s.stopChecks() && s.steps > 0 && s.queue.Peek().Time > s.time {
			if stopped = s.shouldStop(); stopped != "" {
				break
			}
		}

		results := make([]computeResult, 0, batchSize)
		currentTime := s.queue.Peek().Time

		for i := 0; i < batchSize && s.queue.Len() > 0; i++ {
			if s.queue.Peek().Time != currentTime {
				break
			}
			ev := s.queue.Pop()
			s.steps++
			result := s.compute(ev)
			result.eventTime = ev.Time
			results = append(results, result)
		}

		for _, result := range results {
			s.commitResult(result)
		}
	}

	s.endReplay()
	s.log.simEnd(s.time, s.steps, stopped)
	return s.steps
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
		n := s.nodes[ev.NodeID]
		// Recovering a node that is not crashed is a no-op.
		if n == nil || !n.crashed {
			return computeResult{}
		}
		return computeResult{
			ev:         &event{Time: ev.Time, Type: evStart, NodeID: ev.NodeID},
			node:       n,
			handled:    restartNode(s.cfg.Algorithm, n, ev.Time),
			sideEffect: &sideEffect{kind: sideEffectNodeRecover, nodeID: ev.NodeID},
		}

	case evMark:
		return computeResult{mark: ev.Label}

	case evLinkFail:
		return computeResult{
			sideEffect: &sideEffect{kind: sideEffectLinkFail, linkFrom: ev.LinkFrom, linkTo: ev.LinkTo},
		}

	case evLinkRecover:
		return computeResult{
			sideEffect: &sideEffect{kind: sideEffectLinkRecover, linkFrom: ev.LinkFrom, linkTo: ev.LinkTo},
		}

	case evStart, evMessage, evTick:
		n := s.nodes[ev.NodeID]
		if n == nil {
			return computeResult{}
		}
		h := runHandler(s.cfg.Algorithm, n, ev, s.cfg.CheckPayloadIsolation, s.log)
		return computeResult{ev: ev, node: n, handled: h}
	}

	return computeResult{}
}

func (s *Simulator) commitResult(result computeResult) {
	t := result.eventTime

	if se := result.sideEffect; se != nil {
		switch se.kind {
		case sideEffectNodeCrash:
			if n := s.nodes[se.nodeID]; n != nil {
				n.crashed = true
				s.log.nodeCrash(t, se.nodeID)
			}
		case sideEffectNodeRecover:
			if n := s.nodes[se.nodeID]; n != nil {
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

	if n := result.node; n != nil {
		// A node may also crash between compute and commit within the same
		// batch: its actions are dropped as well.
		if result.handled.discarded == "" && n.crashed {
			result.handled.discarded = "node crashed"
		}
		s.commit.commitNodeEvent(t, n, result.ev, result.handled)
	}

	s.time = t
}
