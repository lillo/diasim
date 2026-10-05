package core_test

import (
	"fmt"
	"io"
	"reflect"
	"sync"
	"testing"

	"diasim/pkg/adversary"
	"diasim/pkg/core"
	"diasim/pkg/topology"
)

// Tests for the execution semantics the simulator promises: determinism of
// the event order, no algorithm code running on crashed nodes, and a clean
// restart on recovery (timers set before a crash never fire after it).

var bothModes = []core.ExecutionMode{core.ModeSequential, core.ModeParallel}

// State variables of the test algorithms.
var (
	received = core.NewVar[bool]("received")
	ticks    = core.NewVar[int]("ticks")
	order    = core.NewVar[[]string]("order")
	shared   = core.NewVar[[]int]("shared")
)

// idleAlgo does nothing; useful when only the engine's own events matter.
type idleAlgo struct{}

func (idleAlgo) OnStart(*core.Node)                 {}
func (idleAlgo) OnMessage(*core.Node, core.Message) {}
func (idleAlgo) OnTick(*core.Node)                  {}

// logSignature reduces a log to the fields that must be identical across
// runs with the same configuration and seed.
func logSignature(entries []core.LogEntry) []string {
	sig := make([]string, len(entries))
	for i, e := range entries {
		sig[i] = fmt.Sprintf("%d|%s|%s|%s", e.Time, e.Kind, e.NodeID, e.Details)
	}
	return sig
}

// TestScheduledEventsDeterministicOrder runs the same configuration many
// times: many nodes crash and recover at the same instants, so the order in
// which these simultaneous events are queued must not depend on map
// iteration order.
func TestScheduledEventsDeterministicOrder(t *testing.T) {
	names := make([]string, 40)
	for i := range names {
		names[i] = fmt.Sprintf("N%02d", i)
	}
	ids := nodeIDs(names...)
	crashes := map[core.NodeID]int64{}
	recoveries := map[core.NodeID]int64{}
	for _, id := range ids {
		crashes[id] = 5
		recoveries[id] = 10
	}

	run := func() []string {
		sim := core.New(core.SimConfig{
			Nodes:               ids,
			Topology:            topology.FullMesh(ids),
			Algorithm:           idleAlgo{},
			Seed:                1,
			LogOutput:           io.Discard,
			ScheduledCrashes:    crashes,
			ScheduledRecoveries: recoveries,
		})
		sim.Run()
		return logSignature(sim.Logger().Entries())
	}

	first := run()
	for i := 0; i < 30; i++ {
		if got := run(); !reflect.DeepEqual(first, got) {
			t.Fatalf("run %d produced a different log than run 0 with the same seed", i+1)
		}
	}
}

// TestGraphNodesDeterministic checks that Graph.Nodes returns the same order
// on every call (it is used to build configurations, so it feeds the seed).
func TestGraphNodesDeterministic(t *testing.T) {
	names := make([]string, 50)
	for i := range names {
		names[i] = fmt.Sprintf("N%02d", i)
	}
	g := topology.FullMesh(nodeIDs(names...))
	first := g.Nodes()
	for i := 0; i < 30; i++ {
		if got := g.Nodes(); !reflect.DeepEqual(first, got) {
			t.Fatalf("Graph.Nodes returned a different order on call %d", i+1)
		}
	}
}

// handlerRecorder records every handler invocation, keyed by node. It is
// safe for the parallel engine, where handlers run on different goroutines.
type handlerRecorder struct {
	mu    sync.Mutex
	calls map[core.NodeID][]string
}

func newHandlerRecorder() *handlerRecorder {
	return &handlerRecorder{calls: map[core.NodeID][]string{}}
}

func (r *handlerRecorder) add(id core.NodeID, what string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls[id] = append(r.calls[id], what)
}

func (r *handlerRecorder) get(id core.NodeID) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls[id]...)
}

// lateSender: the sender sends one message to every neighbor at start and
// keeps a timer running; every node records the handlers it executes.
type lateSender struct {
	sender core.NodeID
	rec    *handlerRecorder
}

func (a *lateSender) OnStart(n *core.Node) {
	a.rec.add(n.ID(), "start")
	if n.ID() == a.sender {
		for _, nb := range n.Neighbors() {
			n.Send(nb, "ping")
		}
	}
	n.SetTimer(3)
}

func (a *lateSender) OnMessage(n *core.Node, msg core.Message) {
	a.rec.add(n.ID(), "message")
	received.Set(n, true)
}

func (a *lateSender) OnTick(n *core.Node) {
	a.rec.add(n.ID(), "tick")
}

// TestCrashedNodeRunsNoHandlers: B crashes before the message from A arrives
// and before its own timer fires; no handler of B may run after the crash,
// and B's state must not record the message.
func TestCrashedNodeRunsNoHandlers(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			ids := nodeIDs("A", "B")
			rec := newHandlerRecorder()
			sim := core.New(core.SimConfig{
				Nodes:            ids,
				Topology:         topology.FullMesh(ids),
				Algorithm:        &lateSender{sender: "A", rec: rec},
				Delay:            &core.FixedDelay{Min: 5, Max: 5},
				Seed:             1,
				LogOutput:        io.Discard,
				ScheduledCrashes: map[core.NodeID]int64{"B": 2},
				Mode:             mode,
			})
			sim.Run()

			if got := rec.get("B"); !reflect.DeepEqual(got, []string{"start"}) {
				t.Errorf("handlers run on B = %v, want only [start] (B crashed at t=2)", got)
			}
			if received.Get(sim.Inspect("B")) {
				t.Errorf("crashed node B recorded a message delivered after its crash")
			}
		})
	}
}

// limitedTicker: after every (re)start a node runs a chain of `limit` ticks,
// one every `period` time units, and records the time of each tick through
// the node state (reset on recovery) and the recorder (never reset).
type limitedTicker struct {
	period int64
	limit  int
	rec    *handlerRecorder
}

func (a *limitedTicker) OnStart(n *core.Node) {
	ticks.Set(n, 0)
	n.SetTimer(a.period)
}

func (a *limitedTicker) OnMessage(*core.Node, core.Message) {}

func (a *limitedTicker) OnTick(n *core.Node) {
	count := ticks.Get(n) + 1
	ticks.Set(n, count)
	a.rec.add(n.ID(), "tick")
	if count < a.limit {
		n.SetTimer(a.period)
	}
}

// TestStaleTimersDiscardedAfterRecovery: X starts a tick chain at t=0
// (first tick due at t=10), crashes at t=3 and recovers at t=5, starting a new
// chain. Recovery is a clean restart: the tick set before the crash, due at
// t=10 must not fire, so X ticks exactly `limit` times (at 15, 25, 35).
func TestStaleTimersDiscardedAfterRecovery(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			ids := nodeIDs("X", "Y")
			rec := newHandlerRecorder()
			sim := core.New(core.SimConfig{
				Nodes:               ids,
				Topology:            topology.FullMesh(ids),
				Algorithm:           &limitedTicker{period: 10, limit: 3, rec: rec},
				Seed:                1,
				LogOutput:           io.Discard,
				ScheduledCrashes:    map[core.NodeID]int64{"X": 3},
				ScheduledRecoveries: map[core.NodeID]int64{"X": 5},
				Mode:                mode,
			})
			sim.Run()

			var fires []int64
			for _, e := range sim.Logger().Entries() {
				if e.Kind == "TIMER_FIRE" && e.NodeID == "X" {
					fires = append(fires, e.Time)
				}
			}
			if want := []int64{15, 25, 35}; !reflect.DeepEqual(fires, want) {
				t.Errorf("X timer fires at %v, want %v (timers set before the crash must be discarded)", fires, want)
			}
			if got := len(rec.get("X")); got != 3 {
				t.Errorf("X ran OnTick %d times, want 3", got)
			}
		})
	}
}

// arrivalOrder: every node except the sink sends its ID to the sink at start;
// the sink records the order in which the messages are delivered.
type arrivalOrder struct{ sink core.NodeID }

func (a *arrivalOrder) OnStart(n *core.Node) {
	if n.ID() != a.sink {
		n.Send(a.sink, string(n.ID()))
	}
}

func (a *arrivalOrder) OnMessage(n *core.Node, msg core.Message) {
	order.Set(n, append(order.Get(n), msg.Payload.(string)))
}

func (a *arrivalOrder) OnTick(*core.Node) {}

// TestSimultaneousDeliveryOrderDeterministic: all messages reach the sink at
// the same instant. Each engine must deliver them in the same order on every
// run with the same seed (TestCanonicalOrder fixes which order).
func TestSimultaneousDeliveryOrderDeterministic(t *testing.T) {
	names := []string{"SINK"}
	for i := 0; i < 15; i++ {
		names = append(names, fmt.Sprintf("S%02d", i))
	}
	ids := nodeIDs(names...)

	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			run := func() []string {
				sim := core.New(core.SimConfig{
					Nodes:     ids,
					Topology:  topology.FullMesh(ids),
					Algorithm: &arrivalOrder{sink: "SINK"},
					Delay:     &core.FixedDelay{Min: 1, Max: 1},
					Seed:      1,
					LogOutput: io.Discard,
					Mode:      mode,
				})
				sim.Run()
				return order.Get(sim.Inspect("SINK"))
			}
			first := run()
			if len(first) != len(ids)-1 {
				t.Fatalf("sink received %d messages, want %d", len(first), len(ids)-1)
			}
			for i := 0; i < 30; i++ {
				if got := run(); !reflect.DeepEqual(first, got) {
					t.Fatalf("run %d delivered simultaneous messages in a different order:\n%v\nvs\n%v", i+1, first, got)
				}
			}
		})
	}
}

// chatter: every node forwards each message it receives to all neighbors up
// to a hop limit, producing many simultaneous and crossing messages.
type chatter struct{ hops int }

func (a *chatter) OnStart(n *core.Node) {
	for _, nb := range n.Neighbors() {
		n.Send(nb, a.hops)
	}
}

func (a *chatter) OnMessage(n *core.Node, msg core.Message) {
	if h := msg.Payload.(int); h > 0 {
		for _, nb := range n.Neighbors() {
			n.Send(nb, h-1)
		}
	}
}

func (a *chatter) OnTick(*core.Node) {}

// TestParallelEngineCausality: in the parallel engine every node must handle
// its events in non-decreasing time order — a message must never be
// delivered at a time earlier than an event the node has already processed.
func TestParallelEngineCausality(t *testing.T) {
	names := make([]string, 12)
	for i := range names {
		names[i] = fmt.Sprintf("N%02d", i)
	}
	ids := nodeIDs(names...)
	for seed := int64(1); seed <= 20; seed++ {
		sim := core.New(core.SimConfig{
			Nodes:     ids,
			Topology:  topology.FullMesh(ids),
			Algorithm: &chatter{hops: 2},
			Delay:     &core.SeededDelay{Min: 1, Max: 6},
			Seed:      seed,
			LogOutput: io.Discard,
			Mode:      core.ModeParallel,
		})
		sim.Run()

		last := map[core.NodeID]int64{}
		for _, e := range sim.Logger().Entries() {
			if e.Kind != "MSG_DELIVER" {
				continue
			}
			if e.Time < last[e.NodeID] {
				t.Fatalf("seed %d: node %s handled a message at t=%d after an event at t=%d",
					seed, e.NodeID, e.Time, last[e.NodeID])
			}
			last[e.NodeID] = e.Time
		}
	}
}

// TestByzantineAdversaryActiveInBothEngines: the initiator of a flood is
// Byzantine and silent, so nobody else may receive the value — in the
// sequential and in the parallel engine alike.
func TestByzantineAdversaryActiveInBothEngines(t *testing.T) {
	ids := nodeIDs("A", "B", "C", "D")
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			sim := core.New(core.SimConfig{
				Nodes:     ids,
				Topology:  topology.FullMesh(ids),
				Algorithm: &arrivalOrder{sink: "D"},
				Delay:     &core.FixedDelay{Min: 1, Max: 1},
				Seed:      1,
				LogOutput: io.Discard,
				Mode:      mode,
				Byzantine: &core.ByzantineConfig{
					Adversary:           adversary.Intercept(adversary.Silent{}),
					FixedByzantineNodes: []core.NodeID{"A"},
				},
			})
			sim.Run()
			got := order.Get(sim.Inspect("D"))
			for _, from := range got {
				if from == "A" {
					t.Fatalf("D received a message from the silent Byzantine node A: %v", got)
				}
			}
			if len(got) != 2 {
				t.Fatalf("D received %v, want exactly the messages of B and C", got)
			}
		})
	}
}

// aliasingAlgo shares one slice between its state and the messages it sends,
// then breaks the immutability rule in the way selected by `mode`.
type aliasingAlgo struct {
	sender  core.NodeID
	mutator string // "sender": the sender modifies the slice after sending; "receiver": a receiver modifies it
}

func (a *aliasingAlgo) OnStart(n *core.Node) {
	if n.ID() != a.sender {
		return
	}
	s := []int{1, 2, 3}
	shared.Set(n, s)
	for _, nb := range n.Neighbors() {
		n.Send(nb, s)
	}
	n.SetTimer(1)
}

func (a *aliasingAlgo) OnMessage(n *core.Node, msg core.Message) {
	if a.mutator == "receiver" {
		msg.Payload.([]int)[0] = 42
	}
}

func (a *aliasingAlgo) OnTick(n *core.Node) {
	if a.mutator == "sender" {
		shared.Get(n)[1] = 99
	}
}

// linkDelays is a DelayModel with explicit per-link delays (default 1).
type linkDelays map[[2]core.NodeID]int64

func (d linkDelays) Delay(from, to core.NodeID, _ any) int64 {
	if v, ok := d[[2]core.NodeID{from, to}]; ok {
		return v
	}
	return 1
}

func payloadViolations(sim *core.Simulator) []string {
	var out []string
	for _, e := range sim.Logger().Entries() {
		if e.Kind == "PAYLOAD_MUTATED" {
			out = append(out, string(e.NodeID)+": "+e.Details)
		}
	}
	return out
}

// TestPayloadIsolationCheck: with CheckPayloadIsolation enabled, a payload
// changed after the send or by a receiver is reported; with the check off,
// nothing is reported; a well-behaved algorithm produces no reports.
func TestPayloadIsolationCheck(t *testing.T) {
	ids := nodeIDs("A", "B", "C")
	cfg := func(algo core.Algorithm, mode core.ExecutionMode, check bool) core.SimConfig {
		return core.SimConfig{
			Nodes: ids, Topology: topology.FullMesh(ids), Algorithm: algo,
			Delay: linkDelays{{"A", "B"}: 3, {"A", "C"}: 5},
			Seed:  1, LogOutput: io.Discard, Mode: mode, CheckPayloadIsolation: check,
		}
	}
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			// The sender modifies the shared slice at t=1, before both deliveries.
			sim := core.New(cfg(&aliasingAlgo{sender: "A", mutator: "sender"}, mode, true))
			sim.Run()
			if got := payloadViolations(sim); len(got) != 2 {
				t.Errorf("sender mutation: got reports %v, want one per receiver", got)
			}

			// B modifies the payload at t=3; C receives the same object at t=5.
			sim = core.New(cfg(&aliasingAlgo{sender: "A", mutator: "receiver"}, mode, true))
			sim.Run()
			got := payloadViolations(sim)
			// (C writes 42 again on a value that is already 42: no new change.)
			want := []string{"B: from=A reason=modified by receiver", "C: from=A reason=modified after send"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("receiver mutation: got %v, want %v", got, want)
			}

			// Check disabled: no reports even though the rule is broken.
			sim = core.New(cfg(&aliasingAlgo{sender: "A", mutator: "sender"}, mode, false))
			sim.Run()
			if got := payloadViolations(sim); len(got) != 0 {
				t.Errorf("check disabled: got reports %v", got)
			}

			// Well-behaved algorithm: no reports.
			sim = core.New(cfg(&chatter{hops: 1}, mode, true))
			sim.Run()
			if got := payloadViolations(sim); len(got) != 0 {
				t.Errorf("well-behaved algorithm: got reports %v", got)
			}
		})
	}
}

// TestMaxTimeHorizon: a node that ticks forever stops at the horizon, in
// both engines, after processing exactly the events up to MaxTime.
func TestMaxTimeHorizon(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			ids := nodeIDs("A", "B")
			rec := newHandlerRecorder()
			sim := core.New(core.SimConfig{
				Nodes: ids, Topology: topology.FullMesh(ids),
				Algorithm: &foreverTicker{rec: rec, period: 7},
				LogOutput: io.Discard, Mode: mode, MaxTime: 50,
			})
			steps := sim.Run()
			// Per node: 1 start + ticks at 7, 14, ..., 49.
			if want := 2 * (1 + 7); steps != want {
				t.Errorf("steps = %d, want %d", steps, want)
			}
			for _, e := range sim.Logger().Entries() {
				if e.Time > 50 {
					t.Fatalf("event after the horizon: %v", e)
				}
			}
			if got := rec.get("A"); len(got) != 8 || got[len(got)-1] != "tick@49" {
				t.Errorf("handlers on A = %v, want start and ticks up to 49", got)
			}
		})
	}
}

// foreverTicker sets a periodic timer that never stops.
type foreverTicker struct {
	rec    *handlerRecorder
	period int64
	mu     sync.Mutex
	now    map[core.NodeID]int64
}

func (a *foreverTicker) OnStart(n *core.Node) {
	a.mu.Lock()
	if a.now == nil {
		a.now = map[core.NodeID]int64{}
	}
	a.now[n.ID()] = 0
	a.mu.Unlock()
	a.rec.add(n.ID(), "start")
	n.SetTimer(a.period)
}

func (a *foreverTicker) OnMessage(*core.Node, core.Message) {}

func (a *foreverTicker) OnTick(n *core.Node) {
	a.mu.Lock()
	a.now[n.ID()] += a.period
	at := a.now[n.ID()]
	a.mu.Unlock()
	a.rec.add(n.ID(), fmt.Sprintf("tick@%d", at))
	n.SetTimer(a.period)
}

// lateSenders sends one message to the sink: at start, or (for the nodes in
// late) when a timer set at start fires at time 1.
type lateSenders struct {
	sink core.NodeID
	late map[core.NodeID]bool
}

func (a *lateSenders) OnStart(n *core.Node) {
	switch {
	case n.ID() == a.sink:
	case a.late[n.ID()]:
		n.SetTimer(1)
	default:
		n.Send(a.sink, string(n.ID()))
	}
}

func (a *lateSenders) OnMessage(n *core.Node, msg core.Message) {
	(&arrivalOrder{}).OnMessage(n, msg)
}

func (a *lateSenders) OnTick(n *core.Node) { n.Send(a.sink, string(n.ID())) }

// TestCanonicalOrder fixes the order of simultaneous events, the same in
// both engines: messages created earlier first, then by sender ID; a crash
// scheduled by the simulator comes before the node events of its instant.
func TestCanonicalOrder(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			// All four messages reach SINK at time 6. A and C send at time 1,
			// B and D at time 0.
			ids := nodeIDs("SINK", "D", "C", "B", "A")
			delays := linkDelays{
				{"A", "SINK"}: 5, {"C", "SINK"}: 5,
				{"B", "SINK"}: 6, {"D", "SINK"}: 6,
			}
			sim := core.New(core.SimConfig{
				Nodes: ids, Topology: topology.FullMesh(ids),
				Algorithm: &lateSenders{sink: "SINK", late: map[core.NodeID]bool{"A": true, "C": true}},
				Delay:     delays, LogOutput: io.Discard, Mode: mode,
			})
			sim.Run()
			v := order.Get(sim.Inspect("SINK"))
			if want := []string{"B", "D", "A", "C"}; !reflect.DeepEqual(v, want) {
				t.Errorf("arrival order = %v, want %v", v, want)
			}
		})
		t.Run(string(mode)+"/crash_first", func(t *testing.T) {
			ids := nodeIDs("A", "B")
			rec := newHandlerRecorder()
			sim := core.New(core.SimConfig{
				Nodes: ids, Topology: topology.FullMesh(ids),
				// A's message and B's own timer both arrive at time 3.
				Algorithm: &lateSender{sender: "A", rec: rec},
				Delay:     &core.FixedDelay{Min: 3, Max: 3},
				LogOutput: io.Discard, Mode: mode,
				ScheduledCrashes: map[core.NodeID]int64{"B": 3},
			})
			sim.Run()
			if got := rec.get("B"); len(got) != 1 || got[0] != "start" {
				t.Errorf("handlers on B = %v: the message and the timer due at the crash instant must be discarded", got)
			}
		})
	}
}
