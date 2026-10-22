package core

import (
	"io"
)

// SimConfig is the configuration of a run. Only Nodes, Topology and
// Algorithm are required; the zero value of every other field is a sensible
// default (unit delays, no failures, no adversary, no horizon).
type SimConfig struct {
	// Nodes are the nodes of the run, by name (NewNodes, Numbered). Their
	// order is also the order of simultaneous events of different nodes.
	Nodes Nodes
	// Topology says who can send to whom (see package topology).
	Topology TopologyReader
	// Algorithm is the code every node runs. It is shared by the nodes:
	// keep per-node state in variables (NewVar), not in the Algorithm value.
	Algorithm Algorithm
	// Delay is the delay model (default FixedDelay{1, 1}).
	Delay DelayModel
	// Seed is the seed of the run, and Replication numbers its independent
	// repetitions: every random stream of the run is derived from both (see
	// "Randomness and reproducibility" in the package documentation). To
	// repeat an experiment, keep the seed and vary the
	// replication.
	Seed int64
	// Replication is the number of the independent repetition of a run with
	// the same seed.
	Replication int
	// Failures, if set, is the failure model: which nodes crash and which
	// links fail, when, and for how long — a Schedule of outages, or a
	// random model such as FailureConfig.
	Failures FailureModel
	// Byzantine, if set, chooses the Byzantine nodes and the adversary that
	// runs them.
	Byzantine *ByzantineConfig
	// LogLevel and LogOutput: the trace records at or above LogLevel are
	// printed as text to LogOutput (os.Stdout to see them in the terminal).
	LogLevel Level
	// LogOutput is where the text trace goes; nil prints nothing.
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
	// when it returns true. It may read the simulator (Inspect, Emissions,
	// the Last and Values methods of outputs, IsCrashed, ...) but must not
	// change it.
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
	// the Byzantine nodes. Failures and the choice of Byzantine nodes in the
	// configuration are ignored.
	Replay *Decisions
	// BatchSize is the number of simultaneous events computed together
	// before their effects are committed (default 1). It does not change
	// the execution: an event that crashes, recovers or corrupts a node is
	// a batch of its own.
	BatchSize int
	// MaxTime, if > 0, is the simulation horizon: events scheduled after
	// this logical time are not processed and the run ends ("max time").
	// It is the one way to bound a run, with the same meaning for any
	// number of nodes.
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
	nodes  []*Node // by ID; nodes[NoNode] is nil
	queue  *eventQueue
	seqGen int64
	time   int64
	steps  int
	rs     streams // the random streams of the run
	failed map[[2]NodeID]bool
	log    *Logger
	hd     *handlers   // handlers of node events (compute phase)
	commit *committer  // commit phase
	replay *replayer   // nil unless SimConfig.Replay
	adv    *advRuntime // the adversary's runtime, if there is an adversary
	ended  string      // why the run ended (see EndReason)
	ran    bool        // Run was called
}

// New prepares a run of cfg: it resolves the delay model, creates the nodes,
// chooses the Byzantine nodes and schedules the failures. Nothing runs
// until Run. A configuration that cannot run is a programming error: New
// panics with the error of SimConfig.Validate.
func New(cfg SimConfig) *Simulator {
	if err := cfg.Validate(); err != nil {
		panic(err)
	}
	if cfg.Replay != nil {
		// The algorithms' random choices are part of the recorded run.
		cfg.Seed, cfg.Replication = cfg.Replay.Seed, cfg.Replay.Replication
	}
	rs := newStreams(cfg.Seed, cfg.Replication)

	if cfg.Delay == nil {
		cfg.Delay = &FixedDelay{Min: 1, Max: 1}
	}
	// The models that fix values at the start are resolved in a copy: the
	// configuration is the user's, and may be shared by other runs.
	switch d := cfg.Delay.(type) {
	case *FixedDelay:
		c := *d
		c.resolve(rs.rand(streamStaticDelay, ""))
		cfg.Delay = &c
	case *PerLinkDelay:
		c := *d
		c.resolve(cfg.Topology, cfg.Nodes.All(), rs.rand(streamStaticDelay, ""))
		cfg.Delay = &c
	}

	s := &Simulator{
		cfg:    cfg,
		nodes:  make([]*Node, cfg.Nodes.Len()+1),
		queue:  newEventQueue(),
		rs:     rs,
		failed: make(map[[2]NodeID]bool),
		log:    newLogger(cfg.LogOutput, cfg.LogLevel, !cfg.DiscardTrace, cfg.Trace),
	}

	if cfg.Replay != nil {
		s.replay = &replayer{d: cfg.Replay}
	}
	s.log.nodes = cfg.Nodes
	s.log.run(s.runHeader(), cfg.Nodes, cfg.Seed, cfg.Replication)

	for _, id := range cfg.Nodes.All() {
		s.nodes[id] = newNode(id, &s.cfg.Nodes, cfg.Topology, nil)
		s.nodes[id].rnd.src = rs
	}
	s.commit = &committer{
		nodes: cfg.Nodes, log: s.log, topo: cfg.Topology, delay: cfg.Delay, failed: s.failed,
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
	for _, id := range cfg.Nodes.All() {
		s.pushEvent(&event{Time: 0, Type: evStart, NodeID: id})
	}

	if cfg.Replay != nil {
		s.replaySchedule(cfg.Replay)
	} else {
		if cfg.Failures != nil {
			s.scheduleOutages(cfg.Failures)
		}
		if cfg.Byzantine != nil {
			s.markByzantineNodes(cfg.Byzantine)
		}
	}

	for _, m := range cfg.Marks {
		s.pushEvent(&event{Time: m.Time, Type: evMark, NodeID: NoNode, extra: &eventExtra{label: m.Label}})
	}

	return s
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
		if n := s.node(id); n != nil {
			n.corrupt()
			s.log.nodeByzantine(0, id)
		}
	}
	for _, f := range d.Schedule {
		s.scheduleFailure(failureEvent(f.Time, parseEventType(f.Kind), f.Node, f.From, f.To))
	}
}

// node returns node id, or nil if there is no such node.
func (s *Simulator) node(id NodeID) *Node {
	if id <= NoNode || int(id) >= len(s.nodes) {
		return nil
	}
	return s.nodes[id]
}

// Nodes returns the nodes of the run (SimConfig.Nodes).
func (s *Simulator) Nodes() Nodes { return s.cfg.Nodes }

// Name returns the name of node id.
func (s *Simulator) Name(id NodeID) string { return s.cfg.Nodes.Name(id) }

// ByName returns m with the node IDs replaced by their names, to print the
// outputs of a run or compare them with expected values written by name:
//
//	fmt.Println(core.ByName(sim, outputs.Deliver.Last(sim))) // map[N0:hello N1:hello ...]
func ByName[T any](s *Simulator, m map[NodeID]T) map[string]T {
	out := make(map[string]T, len(m))
	for id, v := range m {
		out[s.cfg.Nodes.Name(id)] = v
	}
	return out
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
		for _, n := range s.nodes[1:] {
			if !n.crashed {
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

// Count returns how many records of kind k the run produced (see
// Logger.Count): sim.Count(core.KindMsgSend) is the number of messages sent.
func (s *Simulator) Count(k Kind) int { return s.log.Count(k) }

// Logger returns the run's trace: Records (typed) and Entries (text), unless
// SimConfig.DiscardTrace.
func (s *Simulator) Logger() *Logger { return s.log }

func (s *Simulator) markByzantineNodes(bc *ByzantineConfig) {
	rng := s.rs.rand(streamByzantine, "")
	if len(bc.FixedByzantineNodes) > 0 {
		for _, id := range bc.FixedByzantineNodes {
			if n := s.node(id); n != nil {
				n.corrupt()
				s.log.nodeByzantine(0, id)
			}
		}
		return
	}

	if bc.ByzantineNodeRate <= 0 {
		return
	}

	ids := s.cfg.Nodes.All()
	rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })

	count := int(float64(len(ids)) * bc.ByzantineNodeRate)
	for i := 0; i < count; i++ {
		if n := s.node(ids[i]); n != nil {
			n.corrupt()
			s.log.nodeByzantine(0, ids[i])
		}
	}
}

// pushEvent queues an event the simulator schedules itself (see event for
// the order of simultaneous events).
func (s *Simulator) pushEvent(e *event) {
	s.seqGen++
	e.CreatedAt, e.Origin = -1, NoNode
	e.SeqNum = s.seqGen
	s.queue.Push(e)
}

// Run executes the simulation and returns the number of events processed
// (steps). A simulator runs once: to run again, create another with New.
func (s *Simulator) Run() int {
	if s.ran {
		panic("core: Simulator.Run called twice; create another simulator with New")
	}
	s.ran = true
	return s.runSequential()
}
