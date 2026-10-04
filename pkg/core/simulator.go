package core

import (
	"io"
	"math/rand"
	"os"
	"sort"
)

// ExecutionMode selects between the sequential (default) event loop and the
// parallel CMB-based engine with barrier synchronization.
type ExecutionMode string

const (
	ModeSequential ExecutionMode = "sequential"
	ModeParallel   ExecutionMode = "parallel"
)

type FailureConfig struct {
	NodeFailureRate    float64
	LinkFailureRate    float64
	FailureDurationMin int64
	FailureDurationMax int64
	FirstFailureAfter  int64
}

type SimConfig struct {
	Nodes     []NodeID
	Topology  TopologyReader
	Algorithm Algorithm
	Delay     DelayModel
	Seed      int64
	Failures  *FailureConfig
	Byzantine *ByzantineConfig
	// ScheduledCrashes maps node IDs to the logical time at which they
	// permanently crash. Used for deterministic failure injection in benchmarks.
	ScheduledCrashes map[NodeID]int64
	// ScheduledRecoveries maps node IDs to the logical time at which they
	// recover from a crash. Used with ScheduledCrashes for temporary failures.
	ScheduledRecoveries map[NodeID]int64
	LogLevel            Level
	LogOutput           io.Writer
	BatchSize           int
	Mode                ExecutionMode
	// MaxSteps limits the total number of events processed. If > 0, the
	// simulation stops after this many steps even if events remain.
	// Used to prevent non-terminating simulations (e.g. flooding ACK
	// retrying forever under Byzantine failures). Only the sequential
	// engine honours it; use MaxTime to bound a run in both engines.
	MaxSteps int
	// MaxTime, if > 0, is the simulation horizon: events scheduled after
	// this logical time are not processed and the run ends. Both engines
	// honour it and process exactly the same events.
	MaxTime int64
	// CheckPayloadIsolation enables a debug check of the rule that message
	// payloads are immutable once sent: a payload changed after the send (by
	// the sender, or by another receiver of the same object) or changed by
	// the receiver's handler is reported as a PAYLOAD_MUTATED log entry.
	// Shared slices and maps between nodes would otherwise be a hidden
	// channel outside the message-passing model. It formats every payload
	// twice per delivery, so it is meant for tests and debugging.
	CheckPayloadIsolation bool
}

type runtimeBuffer struct{ actions []Action }

func (r *runtimeBuffer) AddAction(a Action) { r.actions = append(r.actions, a) }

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

type eventKind string

const (
	eventKindStart   eventKind = "START"
	eventKindMessage eventKind = "MESSAGE"
	eventKindTick    eventKind = "TICK"
)

type computeResult struct {
	eventTime  int64
	kind       eventKind
	fromNode   NodeID
	actions    []Action
	sideEffect *sideEffect
	msg        *Message
	// discarded is set when the event reached its node but no handler ran:
	// the node is crashed, or a timer was set before the node's last restart.
	discarded string
}

type Simulator struct {
	cfg    SimConfig
	nodes  map[NodeID]*Node
	queue  *EventQueue
	seqGen int64
	time   int64
	steps  int
	rng    *rand.Rand
	failed map[[2]NodeID]bool
	log    *Logger
}

func New(cfg SimConfig) *Simulator {
	rng := rand.New(rand.NewSource(cfg.Seed))

	if cfg.Delay == nil {
		cfg.Delay = &FixedDelay{Min: 1, Max: 1}
	}
	switch d := cfg.Delay.(type) {
	case *FixedDelay:
		d.resolve(rng)
	case *PerLinkDelay:
		d.resolve(cfg.Topology, cfg.Nodes, rng)
	case *SeededDelay:
		d.init(rng)
	}

	out := cfg.LogOutput
	if out == nil {
		out = os.Stdout
	}

	s := &Simulator{
		cfg:    cfg,
		nodes:  make(map[NodeID]*Node),
		queue:  NewEventQueue(),
		rng:    rng,
		failed: make(map[[2]NodeID]bool),
		log:    newLogger(out, cfg.LogLevel),
	}

	for _, id := range cfg.Nodes {
		s.nodes[id] = NewNode(id, cfg.Topology, nil)
	}
	for _, id := range cfg.Nodes {
		s.pushEvent(&Event{Time: 0, Type: EventStart, NodeID: id})
	}

	if cfg.Failures != nil {
		s.scheduleProbabilisticFailures(cfg.Failures)
	}

	if cfg.Byzantine != nil {
		s.markByzantineNodes(cfg.Byzantine)
	}

	// Scheduled crashes and recoveries are queued in node-ID order: iterating
	// the maps directly would make the sequence numbers of simultaneous
	// events depend on Go's randomized map iteration.
	for _, id := range sortedNodeIDs(cfg.ScheduledCrashes) {
		s.pushEvent(&Event{Time: cfg.ScheduledCrashes[id], Type: EventCrash, NodeID: id})
	}

	for _, id := range sortedNodeIDs(cfg.ScheduledRecoveries) {
		s.pushEvent(&Event{Time: cfg.ScheduledRecoveries[id], Type: EventNodeRecover, NodeID: id})
	}

	return s
}

func sortedNodeIDs(m map[NodeID]int64) []NodeID {
	ids := make([]NodeID, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (s *Simulator) Logger() *Logger { return s.log }

func (s *Simulator) NodeState(id NodeID) *Node { return s.nodes[id] }

func (s *Simulator) scheduleProbabilisticFailures(fc *FailureConfig) {
	firstAt := fc.FirstFailureAfter
	if firstAt < 1 {
		firstAt = 1
	}
	durMin := fc.FailureDurationMin
	if durMin < 1 {
		durMin = 1
	}
	durMax := fc.FailureDurationMax
	if durMax < durMin {
		durMax = durMin
	}

	randDuration := func() int64 {
		if durMax == durMin {
			return durMin
		}
		return durMin + s.rng.Int63n(durMax-durMin+1)
	}

	if fc.NodeFailureRate > 0 {
		ids := make([]NodeID, len(s.cfg.Nodes))
		copy(ids, s.cfg.Nodes)
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		s.rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })

		count := int(float64(len(ids)) * fc.NodeFailureRate)
		for i := 0; i < count; i++ {
			id := ids[i]
			crashAt := firstAt + s.rng.Int63n(10) + 1
			recoverAt := crashAt + randDuration()
			s.pushEvent(&Event{Time: crashAt, Type: EventCrash, NodeID: id})
			s.pushEvent(&Event{Time: recoverAt, Type: EventNodeRecover, NodeID: id})
		}
	}

	if fc.LinkFailureRate > 0 {
		type edge struct{ from, to NodeID }
		var edges []edge
		for _, from := range s.cfg.Nodes {
			for _, to := range s.cfg.Topology.Neighbors(from) {
				edges = append(edges, edge{from, to})
			}
		}
		sort.Slice(edges, func(i, j int) bool {
			if edges[i].from != edges[j].from {
				return edges[i].from < edges[j].from
			}
			return edges[i].to < edges[j].to
		})
		s.rng.Shuffle(len(edges), func(i, j int) { edges[i], edges[j] = edges[j], edges[i] })

		count := int(float64(len(edges)) * fc.LinkFailureRate)
		for i := 0; i < count; i++ {
			e := edges[i]
			failAt := firstAt + s.rng.Int63n(10) + 1
			recoverAt := failAt + randDuration()
			s.pushEvent(&Event{Time: failAt, Type: EventLinkFail, LinkFrom: e.from, LinkTo: e.to})
			s.pushEvent(&Event{Time: recoverAt, Type: EventLinkRecover, LinkFrom: e.from, LinkTo: e.to})
		}
	}
}

func (s *Simulator) markByzantineNodes(bc *ByzantineConfig) {
	if len(bc.FixedByzantineNodes) > 0 {
		for _, id := range bc.FixedByzantineNodes {
			if n, ok := s.nodes[id]; ok {
				n.SetByzantine(true)
				s.log.nodeByzantine(0, id)
			}
		}
		return
	}

	if bc.ByzantineNodeRate <= 0 {
		return
	}

	ids := make([]NodeID, len(s.cfg.Nodes))
	copy(ids, s.cfg.Nodes)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	s.rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })

	count := int(float64(len(ids)) * bc.ByzantineNodeRate)
	for i := 0; i < count; i++ {
		if n, ok := s.nodes[ids[i]]; ok {
			n.SetByzantine(true)
			s.log.nodeByzantine(0, ids[i])
		}
	}
}

func (s *Simulator) pushEvent(e *Event) {
	s.seqGen++
	e.SeqNum = s.seqGen
	s.queue.Push(e)
}

// Run executes the simulation using the configured execution mode.
// In sequential mode (default) it uses the original single-threaded event loop.
// In parallel mode it uses the CMB-based engine with barrier synchronization.
func (s *Simulator) Run() int {
	if s.cfg.Mode == ModeParallel {
		return s.runParallel()
	}
	return s.runSequential()
}

// runSequential is the original single-threaded event loop (unchanged).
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
			s.commit(result)
		}
	}

	s.log.simEnd(s.time, s.steps)
	return s.steps
}

// beyondHorizon reports whether an event at time t is after SimConfig.MaxTime.
func (s *Simulator) beyondHorizon(t int64) bool {
	return s.cfg.MaxTime > 0 && t > s.cfg.MaxTime
}

func (s *Simulator) compute(ev *Event) computeResult {
	switch ev.Type {

	case EventCrash:
		return computeResult{
			sideEffect: &sideEffect{kind: sideEffectNodeCrash, nodeID: ev.NodeID},
		}

	case EventNodeRecover:
		n := s.nodes[ev.NodeID]
		// Recovering a node that is not crashed is a no-op.
		if n == nil || n.Status() != StatusCrashed {
			return computeResult{}
		}
		buf := &runtimeBuffer{}
		n.runtime = buf
		// Clean restart: empty state, restart count incremented. Timers set
		// before the crash will be discarded when they come due.
		n.restart()
		s.cfg.Algorithm.OnStart(n)
		return computeResult{
			kind:     eventKindStart,
			fromNode: ev.NodeID,
			actions:  buf.actions,
			sideEffect: &sideEffect{
				kind:   sideEffectNodeRecover,
				nodeID: ev.NodeID,
			},
		}

	case EventLinkFail:
		return computeResult{
			sideEffect: &sideEffect{
				kind:     sideEffectLinkFail,
				linkFrom: ev.LinkFrom,
				linkTo:   ev.LinkTo,
			},
		}

	case EventLinkRecover:
		return computeResult{
			sideEffect: &sideEffect{
				kind:     sideEffectLinkRecover,
				linkFrom: ev.LinkFrom,
				linkTo:   ev.LinkTo,
			},
		}

	// A crashed node runs no algorithm code: the event reaches commit only to
	// be logged as discarded (state must not change after a crash).
	case EventStart:
		n := s.nodes[ev.NodeID]
		if n == nil {
			return computeResult{}
		}
		if n.Status() == StatusCrashed {
			return computeResult{kind: eventKindStart, fromNode: ev.NodeID, discarded: "node crashed"}
		}
		buf := &runtimeBuffer{}
		n.runtime = buf
		s.cfg.Algorithm.OnStart(n)
		return computeResult{
			kind:     eventKindStart,
			fromNode: ev.NodeID,
			actions:  buf.actions,
		}

	case EventMessage:
		n := s.nodes[ev.NodeID]
		if n == nil {
			return computeResult{}
		}
		if n.Status() == StatusCrashed {
			return computeResult{kind: eventKindMessage, fromNode: ev.NodeID, msg: ev.Msg, discarded: "node crashed"}
		}
		buf := &runtimeBuffer{}
		n.runtime = buf
		if s.cfg.CheckPayloadIsolation {
			s.checkedOnMessage(ev.Time, n, ev.Msg)
		} else {
			s.cfg.Algorithm.OnMessage(n, *ev.Msg)
		}
		return computeResult{
			kind:     eventKindMessage,
			fromNode: ev.NodeID,
			actions:  buf.actions,
			msg:      ev.Msg,
		}

	case EventTick:
		n := s.nodes[ev.NodeID]
		if n == nil {
			return computeResult{}
		}
		if n.Status() == StatusCrashed {
			return computeResult{kind: eventKindTick, fromNode: ev.NodeID, discarded: "node crashed"}
		}
		if ev.RestartCount != n.RestartCount() {
			return computeResult{kind: eventKindTick, fromNode: ev.NodeID, discarded: "set before restart"}
		}
		buf := &runtimeBuffer{}
		n.runtime = buf
		s.cfg.Algorithm.OnTick(n)
		return computeResult{
			kind:     eventKindTick,
			fromNode: ev.NodeID,
			actions:  buf.actions,
		}
	}

	return computeResult{}
}

func (s *Simulator) commit(result computeResult) {
	t := result.eventTime

	if se := result.sideEffect; se != nil {
		switch se.kind {
		case sideEffectNodeCrash:
			if n := s.nodes[se.nodeID]; n != nil {
				n.SetStatus(StatusCrashed)
				s.log.nodeCrash(t, se.nodeID)
			}
		case sideEffectNodeRecover:
			if n := s.nodes[se.nodeID]; n != nil {
				n.SetStatus(StatusAlive)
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

	from := result.fromNode
	if from != "" {
		n := s.nodes[from]
		// A node may also crash between compute and commit within the same
		// batch: its actions are dropped as well.
		if result.discarded == "" && (n == nil || n.Status() == StatusCrashed) {
			result.discarded = "node crashed"
		}
		if result.discarded != "" {
			switch result.kind {
			case eventKindMessage:
				if result.msg != nil {
					s.log.msgDropped(t, result.msg.From, result.msg.To, result.discarded)
				}
			case eventKindTick:
				s.log.timerDiscarded(t, from, result.discarded)
			}
			s.time = t
			return
		}
	}

	switch result.kind {
	case eventKindStart:
		s.log.nodeStart(t, from)
	case eventKindMessage:
		if result.msg != nil {
			s.log.msgDeliver(t, result.msg.From, result.msg.To, result.msg.Payload)
		}
	case eventKindTick:
		s.log.timerFire(t, from)
	}

	// Intercept actions from Byzantine nodes.
	actions := result.actions
	if from != "" && s.cfg.Byzantine != nil && s.cfg.Byzantine.Adversary != nil {
		if n := s.nodes[from]; n != nil && n.IsByzantine() {
			neighbors := s.cfg.Topology.Neighbors(from)
			var intercepted []Action
			for _, a := range actions {
				if a.Type == ActionSend {
					modified := s.cfg.Byzantine.Adversary.InterceptSend(from, a, neighbors, s.rng)
					for _, ma := range modified {
						s.log.byzantineSend(t, from, ma.SendTo, ma.Payload)
					}
					intercepted = append(intercepted, modified...)
				} else {
					intercepted = append(intercepted, a)
				}
			}
			actions = intercepted
		}
	}

	for _, a := range actions {
		switch a.Type {

		case ActionSend:
			to := a.SendTo
			s.log.msgSend(t, from, to, a.Payload)
			if !s.cfg.Topology.HasEdge(from, to) {
				s.log.msgDropped(t, from, to, "not a neighbor")
				continue
			}
			if s.failed[[2]NodeID{from, to}] {
				s.log.msgDropped(t, from, to, "link failed")
				continue
			}
			delay := s.cfg.Delay.Delay(from, to, a.Payload)
			if delay < 1 {
				delay = 1
			}
			deliverAt := t + delay
			msg := &Message{From: from, To: to, Payload: a.Payload}
			if s.cfg.CheckPayloadIsolation {
				msg.fingerprint = payloadFingerprint(a.Payload)
			}
			s.pushEvent(&Event{Time: deliverAt, Type: EventMessage, NodeID: to, Msg: msg})
			s.log.msgScheduled(t, from, to, deliverAt, a.Payload)

		case ActionSetTimer:
			fireAt := t + a.Delay
			s.pushEvent(&Event{Time: fireAt, Type: EventTick, NodeID: from,
				RestartCount: s.nodes[from].RestartCount()})
			s.log.timerSet(t, from, fireAt)
		}
	}

	s.time = t
}

// checkedOnMessage runs OnMessage and verifies that the payload is the one
// that was sent and that the handler leaves it unchanged.
func (s *Simulator) checkedOnMessage(t int64, n *Node, msg *Message) {
	checkPayload(s.log, t, msg, "modified after send")
	s.cfg.Algorithm.OnMessage(n, *msg)
	checkPayload(s.log, t, msg, "modified by receiver")
}

func checkPayload(log *Logger, t int64, msg *Message, reason string) {
	if fp := payloadFingerprint(msg.Payload); fp != msg.fingerprint {
		log.payloadMutated(t, msg.From, msg.To, reason)
		msg.fingerprint = fp // report each change once
	}
}
