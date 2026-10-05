package core

import (
	"fmt"
	"io"
	"os"
	"sort"
)

// ExecutionMode selects between the sequential (default) event loop and the
// parallel CMB-based engine with barrier synchronization.
type ExecutionMode string

// The execution modes. Both run the same execution (same trace, same final
// state); the parallel one does not support global adversaries.
const (
	// ModeSequential processes the events with a single queue (default).
	ModeSequential ExecutionMode = "sequential"
	// ModeParallel runs one logical process per node, synchronized by
	// barriers (conservative parallel discrete-event simulation).
	ModeParallel ExecutionMode = "parallel"
)

// FailureConfig draws crashes and link failures at random, from the run's
// failure stream. Each failure starts at FirstFailureAfter plus a random
// 1..10 and lasts a random duration in [FailureDurationMin,
// FailureDurationMax], after which the node recovers (a clean restart) or
// the link works again.
type FailureConfig struct {
	// NodeFailureRate is the fraction of the nodes that crash (once).
	NodeFailureRate float64
	// LinkFailureRate is the fraction of the directed links that fail
	// (once).
	LinkFailureRate float64
	// FailureDurationMin and FailureDurationMax bound how long a failure
	// lasts (at least 1).
	FailureDurationMin, FailureDurationMax int64
	// FirstFailureAfter is the earliest time of a failure (at least 1).
	FirstFailureAfter int64
}

// SimConfig is the configuration of a run. Only Nodes, Topology and
// Algorithm are required; the zero value of every other field is a sensible
// default (unit delays, no failures, no adversary, no horizon).
type SimConfig struct {
	// Nodes are the nodes of the run.
	Nodes []NodeID
	// Topology says who can send to whom (see package topology).
	Topology TopologyReader
	// Algorithm is the code every node runs. It is shared by the nodes:
	// keep per-node state in variables (NewVar), not in the Algorithm value.
	Algorithm Algorithm
	// Delay is the delay model (default FixedDelay{1, 1}).
	Delay DelayModel
	// Seed identifies the scenario and Replication the independent
	// repetition of it: every random stream of the run is derived from both
	// (see streams.go). To repeat an experiment, keep the seed and vary the
	// replication.
	Seed int64
	// Replication is the independent repetition of the scenario.
	Replication int
	// Failures, if set, draws crashes and link failures at random.
	Failures *FailureConfig
	// Byzantine, if set, chooses the Byzantine nodes and the adversary that
	// runs them.
	Byzantine *ByzantineConfig
	// ScheduledCrashes maps node IDs to the logical time at which they
	// permanently crash. Used for deterministic failure injection in benchmarks.
	ScheduledCrashes map[NodeID]int64
	// ScheduledRecoveries maps node IDs to the logical time at which they
	// recover from a crash. Used with ScheduledCrashes for temporary failures.
	ScheduledRecoveries map[NodeID]int64
	// LogLevel and LogOutput: the trace records at or above LogLevel are
	// printed as text to LogOutput (os.Stdout if nil; io.Discard for none).
	LogLevel Level
	// LogOutput is where the text trace goes (os.Stdout if nil).
	LogOutput io.Writer
	// Trace lists further destinations of the trace records, e.g. a JSON
	// Lines file (package trace) or an observer computing metrics.
	Trace []Sink
	// DiscardTrace does not keep the trace in memory (Logger.Records and
	// Entries return nothing): for large runs whose trace goes to a sink.
	DiscardTrace bool
	// StopOnRequest ends the run after the instant in which every node that
	// is not crashed (at least one) has called Node.RequestStop.
	StopOnRequest bool
	// StopWhen, if set, is evaluated after every instant, and the run ends
	// when it returns true. It may read the simulator (Inspect, Outputs,
	// IsCrashed, ...) but must not change it. With StopOnRequest or StopWhen
	// the parallel engine synchronizes at every instant, which slows it.
	StopWhen func(*Simulator) bool
	// Marks are phase markers of the scenario (start of the warm-up, of an
	// attack, ...), recorded in the trace at their time.
	Marks []Mark
	// Threat is what the adversary can do to the messages of correct nodes;
	// the zero value is the standard BFT model (see ThreatModel).
	Threat ThreatModel
	// Loss, if set, loses messages at random (see package network).
	Loss LossModel
	// Replay, if set, takes the simulator's decisions from a recorded run
	// (DecisionsFrom): the delay of every message, the failure schedule and
	// the Byzantine nodes. Failures, ScheduledCrashes, ScheduledRecoveries
	// and the choice of Byzantine nodes in the configuration are ignored.
	Replay *Decisions
	// BatchSize is the number of simultaneous events of the sequential
	// engine computed together before their effects are committed (default
	// 1). It does not change the execution.
	BatchSize int
	// Mode selects the engine (default ModeSequential).
	Mode ExecutionMode
	// MaxTime, if > 0, is the simulation horizon: events scheduled after
	// this logical time are not processed and the run ends ("max time").
	// It is the one way to bound a run, with the same meaning for any
	// number of nodes; both engines process exactly the same events.
	// Without it a run goes on while there are events: algorithms that
	// never stop their timers (heartbeats) need MaxTime or StopWhen.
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

// Simulator runs one simulation. Create it with New, run it with Run, then
// read the outcome: the nodes' state (Inspect), their outputs (Emissions,
// and the Output methods), the trace (Logger), why the run ended
// (EndReason).
type Simulator struct {
	cfg    SimConfig
	nodes  map[NodeID]*Node
	queue  *eventQueue
	seqGen int64
	time   int64
	steps  int
	rs     streams // the random streams of the run
	failed map[[2]NodeID]bool
	log    *Logger
	hd     *handlers   // handlers of node events (sequential engine)
	commit *committer  // commit phase of the sequential engine
	replay *replayer   // nil unless SimConfig.Replay
	adv    *advRuntime // the adversary's runtime (sequential engine)
	ended  string      // why the run ended (see EndReason)
}

// New prepares a run of cfg: it resolves the delay model, creates the nodes,
// chooses the Byzantine nodes and schedules the failures. Nothing runs
// until Run.
func New(cfg SimConfig) *Simulator {
	if cfg.Replay != nil {
		// The algorithms' random choices are part of the recorded run.
		cfg.Seed, cfg.Replication = cfg.Replay.Seed, cfg.Replay.Replication
	}
	rs := newStreams(cfg.Seed, cfg.Replication)

	if cfg.Delay == nil {
		cfg.Delay = &FixedDelay{Min: 1, Max: 1}
	}
	switch d := cfg.Delay.(type) {
	case *FixedDelay:
		d.resolve(rs.rand(streamStaticDelay, ""))
	case *PerLinkDelay:
		d.resolve(cfg.Topology, cfg.Nodes, rs.rand(streamStaticDelay, ""))
	}

	out := cfg.LogOutput
	if out == nil {
		out = os.Stdout
	}

	s := &Simulator{
		cfg:    cfg,
		nodes:  make(map[NodeID]*Node),
		queue:  newEventQueue(),
		rs:     rs,
		failed: make(map[[2]NodeID]bool),
		log:    newLogger(out, cfg.LogLevel, !cfg.DiscardTrace, cfg.Trace),
	}

	if cfg.Replay != nil {
		s.replay = &replayer{d: cfg.Replay}
	}
	s.log.run(s.runHeader(), cfg.Seed, cfg.Replication)

	for _, id := range cfg.Nodes {
		s.nodes[id] = newNode(id, cfg.Topology, nil)
		s.nodes[id].rnd.src = rs
	}
	s.commit = &committer{
		log: s.log, topo: cfg.Topology, delay: cfg.Delay, failed: s.failed,
		checkPayloads: cfg.CheckPayloadIsolation, schedule: s.queue.Push,
		replay: s.replay,
	}
	s.hd = &handlers{algo: cfg.Algorithm, checkPayloads: cfg.CheckPayloadIsolation, log: s.log}
	s.commit.loss = cfg.Loss
	if cfg.Byzantine != nil && cfg.Byzantine.Adversary != nil {
		s.commit.adversary = cfg.Byzantine.Adversary
		s.hd.adv = cfg.Byzantine.Adversary
		s.adv = newAdvRuntime(s, cfg.Byzantine.Adversary)
		s.commit.adv = s.adv
		s.hd.learn = s.adv.learn
	}
	for _, id := range cfg.Nodes {
		s.pushEvent(&event{Time: 0, Type: evStart, NodeID: id})
	}

	if cfg.Replay != nil {
		s.replaySchedule(cfg.Replay)
	} else {
		if cfg.Failures != nil {
			s.scheduleProbabilisticFailures(cfg.Failures)
		}
		if cfg.Byzantine != nil {
			s.markByzantineNodes(cfg.Byzantine)
		}
		s.scheduleFailures(cfg)
	}

	for _, m := range cfg.Marks {
		s.pushEvent(&event{Time: m.Time, Type: evMark, Label: m.Label})
	}

	return s
}

// scheduleFailures queues the crashes and recoveries of the configuration,
// in node-ID order: iterating the maps directly would make the sequence
// numbers of simultaneous events depend on Go's randomized map iteration.
func (s *Simulator) scheduleFailures(cfg SimConfig) {
	for _, id := range sortedNodeIDs(cfg.ScheduledCrashes) {
		s.scheduleFailure(&event{Time: cfg.ScheduledCrashes[id], Type: evCrash, NodeID: id})
	}
	for _, id := range sortedNodeIDs(cfg.ScheduledRecoveries) {
		s.scheduleFailure(&event{Time: cfg.ScheduledRecoveries[id], Type: evNodeRecover, NodeID: id})
	}
}

// scheduleFailure queues a failure or recovery and records it in the trace,
// where it is a decision of the run (see replay.go).
func (s *Simulator) scheduleFailure(ev *event) {
	s.pushEvent(ev)
	s.log.schedule(ev)
}

// replaySchedule takes the Byzantine nodes and the failure schedule from a
// recorded run, in the recorded order.
func (s *Simulator) replaySchedule(d *Decisions) {
	for _, id := range d.Byzantine {
		if n, ok := s.nodes[id]; ok {
			n.byzantine = true
			s.log.nodeByzantine(0, id)
		}
	}
	for _, f := range d.Schedule {
		s.scheduleFailure(&event{Time: f.Time, Type: eventType(f.Kind), NodeID: f.Node, LinkFrom: f.From, LinkTo: f.To})
	}
}

// IDs returns the node IDs prefix0 .. prefix(n-1), e.g. IDs("N", 3) =
// [N0 N1 N2].
func IDs(prefix string, n int) []NodeID {
	ids := make([]NodeID, n)
	for i := range ids {
		ids[i] = NodeID(fmt.Sprintf("%s%d", prefix, i))
	}
	return ids
}

// Time returns the current simulation time: after Run, the time of the
// last event processed.
func (s *Simulator) Time() int64 { return s.time }

// EndReason says why a finished run ended: "" if it ran out of events,
// "max time", or "stopped: ..." (stop conditions, divergence
// of a replay).
func (s *Simulator) EndReason() string { return s.ended }

// Mark is a phase marker of the scenario.
type Mark struct {
	// Time is when the phase starts.
	Time int64
	// Label names the phase in the trace.
	Label string
}

func (s *Simulator) stopChecks() bool { return s.cfg.StopOnRequest || s.cfg.StopWhen != nil }

// shouldStop evaluates the stop conditions after an instant and says why the
// run must end ("" if it must not).
func (s *Simulator) shouldStop() string {
	if s.cfg.StopOnRequest {
		live, all := 0, true
		for _, id := range s.cfg.Nodes {
			if n := s.nodes[id]; !n.crashed {
				live++
				all = all && n.stopRequested
			}
		}
		if live > 0 && all {
			return "every node requested it"
		}
	}
	if s.cfg.StopWhen != nil && s.cfg.StopWhen(s) {
		return "StopWhen"
	}
	return ""
}

func sortedNodeIDs(m map[NodeID]int64) []NodeID {
	ids := make([]NodeID, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// Logger returns the run's trace: Records (typed) and Entries (text), unless
// SimConfig.DiscardTrace.
func (s *Simulator) Logger() *Logger { return s.log }

func (s *Simulator) scheduleProbabilisticFailures(fc *FailureConfig) {
	rng := s.rs.rand(streamFailures, "")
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
		return durMin + rng.Int63n(durMax-durMin+1)
	}

	if fc.NodeFailureRate > 0 {
		ids := make([]NodeID, len(s.cfg.Nodes))
		copy(ids, s.cfg.Nodes)
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })

		count := int(float64(len(ids)) * fc.NodeFailureRate)
		for i := 0; i < count; i++ {
			id := ids[i]
			crashAt := firstAt + rng.Int63n(10) + 1
			recoverAt := crashAt + randDuration()
			s.scheduleFailure(&event{Time: crashAt, Type: evCrash, NodeID: id})
			s.scheduleFailure(&event{Time: recoverAt, Type: evNodeRecover, NodeID: id})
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
		rng.Shuffle(len(edges), func(i, j int) { edges[i], edges[j] = edges[j], edges[i] })

		count := int(float64(len(edges)) * fc.LinkFailureRate)
		for i := 0; i < count; i++ {
			e := edges[i]
			failAt := firstAt + rng.Int63n(10) + 1
			recoverAt := failAt + randDuration()
			s.scheduleFailure(&event{Time: failAt, Type: evLinkFail, LinkFrom: e.from, LinkTo: e.to})
			s.scheduleFailure(&event{Time: recoverAt, Type: evLinkRecover, LinkFrom: e.from, LinkTo: e.to})
		}
	}
}

func (s *Simulator) markByzantineNodes(bc *ByzantineConfig) {
	rng := s.rs.rand(streamByzantine, "")
	if len(bc.FixedByzantineNodes) > 0 {
		for _, id := range bc.FixedByzantineNodes {
			if n, ok := s.nodes[id]; ok {
				n.byzantine = true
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
	rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })

	count := int(float64(len(ids)) * bc.ByzantineNodeRate)
	for i := 0; i < count; i++ {
		if n, ok := s.nodes[ids[i]]; ok {
			n.byzantine = true
			s.log.nodeByzantine(0, ids[i])
		}
	}
}

// pushEvent queues an event the simulator schedules itself (see event for
// the order of simultaneous events).
func (s *Simulator) pushEvent(e *event) {
	s.seqGen++
	e.CreatedAt = -1
	e.SeqNum = s.seqGen
	s.queue.Push(e)
}

// Run executes the simulation with the configured engine and returns the
// number of events processed (steps). The parallel engine panics if the
// adversary is not local (LocalAdversary).
func (s *Simulator) Run() int {
	if s.cfg.Mode == ModeParallel {
		return s.runParallel()
	}
	return s.runSequential()
}
