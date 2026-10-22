// Package core is the DIASIM simulator: a deterministic discrete-event
// simulator of distributed algorithms. An algorithm is the code each node
// runs, written as handlers that react to events; the simulator decides
// which events happen and when — message delays, failures, the adversary —
// runs the handlers, and records a trace of everything. Given the same
// configuration and the same seed, a run is always the same execution.
//
// # A first simulation
//
// An algorithm implements [Algorithm]: OnStart when a node starts, OnMessage
// when a message is delivered, OnTick when a timer fires. Handlers act
// through the [Node] they receive.
//
//	type Flood struct{ Initiator core.NodeID }
//
//	var got = core.NewVar[bool]("got")
//
//	func (a *Flood) OnStart(n *core.Node) {
//		if n.ID() == a.Initiator {
//			got.Set(n, true)
//			outputs.Deliver.Emit(n, "hello")
//			n.Broadcast("hello")
//		}
//	}
//
//	func (a *Flood) OnMessage(n *core.Node, m core.Message) {
//		if !got.Get(n) {
//			got.Set(n, true)
//			outputs.Deliver.Emit(n, m.Payload)
//			n.Broadcast(m.Payload, m.From) // to every neighbour but the sender
//		}
//	}
//
//	func (a *Flood) OnTick(*core.Node) {}
//
//	nodes := core.Numbered("N", 5) // N0 ... N4
//	sim := core.New(core.SimConfig{
//		Nodes: nodes, Topology: topology.Ring(nodes),
//		Algorithm: &Flood{Initiator: nodes.ID("N0")},
//		Delay:     &core.SeededDelay{Min: 1, Max: 5},
//		Seed:      42,
//	})
//	sim.Run()
//	fmt.Println(core.ByName(sim, outputs.Deliver.Last(sim))) // what every node delivered
//
// [SimConfig] describes the run: nodes and topology, the algorithm, the
// delay model, failures, Byzantine nodes and adversary, the horizon, where
// the trace goes.
//
// Nodes have names, which the user chooses and the trace prints, and IDs
// ([NodeID]), which the simulator and the algorithms use: [Nodes] is the
// table between the two ([NewNodes], [Numbered]). The zero value of a
// NodeID, [NoNode], means "no node". Values that hold IDs print them by name
// in the trace ([Nodes.Sprint]; a message can choose its own form with
// [Describer]). The examples in github.com/lillo/diasim/examples are
// complete algorithms with their tests.
//
// # Writing an algorithm
//
// Node state lives in typed variables declared once at package level:
// [NewVar] for volatile state, lost when the node crashes, and
// [NewStableVar] for what must survive a crash (what a node delivered,
// voted, logged). A [Var] is read with Get and written with Set; the
// simulator can read it too ([Simulator.Inspect]), which is how tests and
// oracles look inside a node.
//
// Messages are sent with [Node.Send], [Node.Broadcast] (to the neighbours,
// minus some) and [Node.Multicast]. A payload is any value, immutable once
// sent: never send a slice or a map that the sender or a receiver will
// modify (SimConfig.CheckPayloadIsolation detects it).
//
// Timers are declared with [NewTimer] and armed on a node with Start or
// Every; in OnTick, [Timer.Fired] says which one fired. A timer belongs to
// the node: a crash discards it.
//
// What an algorithm produces is declared with [NewOutput] — a delivery, a
// decision, the recognised leader, the committed entries — with its
// [Semantics] (Once, Sequence, Current); package
// github.com/lillo/diasim/pkg/outputs holds a shared vocabulary. Outputs are what tests, oracles and the measures of
// package metrics read: the observable behaviour, independent of how the
// node stores its state. A second value of a Once output is recorded as a
// [Violation].
//
// [Node.Now] is the logical time, [Node.Rand] the node's own random stream
// (reproducible from the seed), [Node.Note] writes a line in the trace, and
// [Node.RequestStop] asks to end the run (SimConfig.StopOnRequest).
//
// Rules that keep runs reproducible: handlers must not use other sources of
// randomness or time, must not share memory between nodes, and must not let
// Go's random map iteration order decide what is sent.
//
// # The execution model
//
// Time is logical, in integer units. Every message has a delay of at least
// 1, drawn by the [DelayModel]; every timer fires at least 1 unit later.
//
// The simulator processes events in a canonical order: by time, then the
// events it scheduled itself (start, failures and recoveries) in the order
// it created them, then the events nodes created (messages, timers) by
// creation time, creating node and the order that node created them. The
// order does not depend on the engine, so each node sees the same sequence
// of events.
//
// Each event is handled in two phases. In the compute phase the handler
// runs and records what it wants to do (sends, timers, outputs); in the
// commit phase the simulator carries it out: it draws the delays, applies
// losses, the threat model and the adversary, and schedules the resulting
// events. A handler therefore never sees the effect of its own sends.
//
// A node fails by crashing: from then on it handles no event, and messages
// to it are dropped. When it recovers it restarts cleanly: volatile state
// and timers are gone, stable variables are kept, and OnStart runs again
// ([Simulator.RestartCount] counts the restarts). Links can fail and
// recover too, and a [LossModel] can lose messages.
//
// The simulator supports both failure models of the literature, and says
// which nodes a specification constrains in each: when crashes are for good
// (crash-stop), the correct nodes ([Simulator.IsCorrect]: never crashed nor
// Byzantine during the run); when nodes crash and recover (crash-recovery),
// the nodes that stay up in the end ([Simulator.IsUp], read after the run).
//
// A run ends when no event is left, at the horizon (SimConfig.MaxTime: the
// one way to bound a run), or by a stop condition (SimConfig.StopWhen,
// StopOnRequest); [Simulator.EndReason] says which. Algorithms that never
// stop their timers — heartbeats — need a horizon or a stop condition.
//
// # Randomness and reproducibility
//
// Every random choice comes from a stream derived from SimConfig.Seed and
// SimConfig.Replication, one stream per component and node (delays per
// sender, failures, Byzantine nodes, adversary, each node's algorithm,
// losses). Seed is the seed of the run, and Replication numbers its
// independent repetitions: to repeat an experiment, keep the seed and vary
// the replication. Because components do not share streams, a change in one —
// an extra message, a different adversary — does not change the choices of
// the others.
//
// # Failures, Byzantine nodes and adversaries
//
// Crashes and link failures come from the failure model
// (SimConfig.Failures): a [Schedule] of [Outage]s for targeted runs, or a
// model that draws them at random ([FailureConfig]). Byzantine
// nodes ([ByzantineConfig]) are run by an [Adversary]: it sees their events
// and decides what they do ([Puppet]), and it can intercept every message
// in flight and act on the network at every instant ([Control]), within
// what the [ThreatModel] allows — by default it cannot forge the sender of
// a correct node, tamper with or replay its messages. Package
// github.com/lillo/diasim/pkg/adversary holds ready-made strategies.
//
// # Traces, oracles and replay
//
// The run is recorded as a sequence of typed [Record]s (sends, deliveries,
// drops, timers, outputs, failures, the adversary's actions), kept in
// memory ([Simulator.Logger]), printed as text (SimConfig.LogOutput,
// LogLevel) and sent to further sinks (SimConfig.Trace: package
// github.com/lillo/diasim/pkg/trace writes JSON Lines and shows a run
// grouped by step). Each record names the node and the event that caused
// it.
//
// After the run, [Simulator.Inspect] reads a node's state, Output methods
// and [Simulator.Emissions] its outputs, [Simulator.Violations] the
// violations of output semantics: tests and oracles are written on these.
//
// The decisions of a run — delays, failures, Byzantine nodes — can be
// extracted from its trace ([DecisionsFrom]) and replayed
// (SimConfig.Replay); a replay that diverges says where.
//
// # Experiments
//
// A single simulation is the unit of package
// github.com/lillo/diasim/pkg/experiment, which runs campaigns of them —
// parameters, scenarios, replications and measures — with the measures of
// github.com/lillo/diasim/pkg/metrics; the Python package pydiasim, in the
// repository, analyses their results.
package core
