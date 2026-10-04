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
	typ        eventType // evStart, evMessage or evTick for node events; "" otherwise
	node       *Node
	actions    []Action
	sideEffect *sideEffect
	msg        *Message
	// discarded is set when the event reached its node but no handler ran.
	discarded string
}

func (s *Simulator) runSequential() int {
	s.log.simStart(s.time, len(s.cfg.Nodes))

	batchSize := s.cfg.BatchSize
	if batchSize < 1 {
		batchSize = 1
	}

	for s.queue.Len() > 0 {
		if s.cfg.MaxSteps > 0 && s.steps >= s.cfg.MaxSteps {
			break
		}
		if s.beyondHorizon(s.queue.Peek().Time) {
			break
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

	s.log.simEnd(s.time, s.steps)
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
		if n == nil || n.status != StatusCrashed {
			return computeResult{}
		}
		return computeResult{
			typ:        evStart,
			node:       n,
			actions:    restartNode(s.cfg.Algorithm, n),
			sideEffect: &sideEffect{kind: sideEffectNodeRecover, nodeID: ev.NodeID},
		}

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
		actions, discarded := runHandler(s.cfg.Algorithm, n, ev, s.cfg.CheckPayloadIsolation, s.log)
		return computeResult{typ: ev.Type, node: n, actions: actions, msg: ev.Msg, discarded: discarded}
	}

	return computeResult{}
}

func (s *Simulator) commitResult(result computeResult) {
	t := result.eventTime

	if se := result.sideEffect; se != nil {
		switch se.kind {
		case sideEffectNodeCrash:
			if n := s.nodes[se.nodeID]; n != nil {
				n.setStatus(StatusCrashed)
				s.log.nodeCrash(t, se.nodeID)
			}
		case sideEffectNodeRecover:
			if n := s.nodes[se.nodeID]; n != nil {
				n.setStatus(StatusAlive)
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

	if n := result.node; n != nil {
		// A node may also crash between compute and commit within the same
		// batch: its actions are dropped as well.
		if result.discarded == "" && n.status == StatusCrashed {
			result.discarded = "node crashed"
		}
		s.commit.commitNodeEvent(t, n, result.typ, result.msg, result.actions, result.discarded)
	}

	s.time = t
}
