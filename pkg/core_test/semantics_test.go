package core_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"sync"
	"testing"

	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/topology"
)

// Tests for the execution semantics the simulator promises: determinism of
// the event order, no algorithm code running on crashed nodes, and a clean
// restart on recovery (timers set before a crash never fire after it).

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
		sig[i] = fmt.Sprintf("%d|%s|%s|%s", e.Time, e.Kind, e.Node, e.Details)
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
	nodes := core.NewNodes(names...)
	outages := core.Schedule{}
	for _, id := range nodes.All() {
		outages = append(outages, core.Outage{Node: id, At: 5, Until: 10})
	}

	run := func() []string {
		sim := core.New(core.SimConfig{
			Nodes:     nodes,
			Topology:  topology.FullMesh(nodes),
			Algorithm: idleAlgo{},
			Seed:      1,
			LogOutput: io.Discard,
			Failures:  outages,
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
	g := topology.FullMesh(core.NewNodes(names...))
	first := g.Nodes()
	for i := 0; i < 30; i++ {
		if got := g.Nodes(); !reflect.DeepEqual(first, got) {
			t.Fatalf("Graph.Nodes returned a different order on call %d", i+1)
		}
	}
}

// handlerRecorder records every handler invocation, keyed by node name.
type handlerRecorder struct {
	mu    sync.Mutex
	calls map[string][]string
}

func newHandlerRecorder() *handlerRecorder {
	return &handlerRecorder{calls: map[string][]string{}}
}

func (r *handlerRecorder) add(n *core.Node, what string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls[n.Name()] = append(r.calls[n.Name()], what)
}

func (r *handlerRecorder) get(name string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls[name]...)
}

// lateSender: the sender sends one message to every neighbor at start and
// keeps a timer running; every node records the handlers it executes.
type lateSender struct {
	sender string // name
	rec    *handlerRecorder
}

func (a *lateSender) OnStart(n *core.Node) {
	a.rec.add(n, "start")
	if n.Name() == a.sender {
		for nb := range n.Neighbors() {
			n.Send(nb, "ping")
		}
	}
	n.SetTimer(3)
}

func (a *lateSender) OnMessage(n *core.Node, msg core.Message) {
	a.rec.add(n, "message")
	received.Set(n, true)
}

func (a *lateSender) OnTick(n *core.Node) {
	a.rec.add(n, "tick")
}

// TestCrashedNodeRunsNoHandlers: B crashes before the message from A arrives
// and before its own timer fires; no handler of B may run after the crash,
// and B's state must not record the message.
func TestCrashedNodeRunsNoHandlers(t *testing.T) {
	nodes := core.NewNodes("A", "B")
	rec := newHandlerRecorder()
	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.FullMesh(nodes),
		Algorithm: &lateSender{sender: "A", rec: rec},
		Delay:     &core.FixedDelay{Min: 5, Max: 5},
		Seed:      1,
		LogOutput: io.Discard,
		Failures:  core.Schedule{{Node: nodes.ID("B"), At: 2}},
	})
	sim.Run()

	if got := rec.get("B"); !reflect.DeepEqual(got, []string{"start"}) {
		t.Errorf("handlers run on B = %v, want only [start] (B crashed at t=2)", got)
	}
	if received.Get(sim.Inspect(nodes.ID("B"))) {
		t.Errorf("crashed node B recorded a message delivered after its crash")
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
	a.rec.add(n, "tick")
	if count < a.limit {
		n.SetTimer(a.period)
	}
}

// TestStaleTimersDiscardedAfterRecovery: X starts a tick chain at t=0
// (first tick due at t=10), crashes at t=3 and recovers at t=5, starting a new
// chain. Recovery is a clean restart: the tick set before the crash, due at
// t=10 must not fire, so X ticks exactly `limit` times (at 15, 25, 35).
func TestStaleTimersDiscardedAfterRecovery(t *testing.T) {
	nodes := core.NewNodes("X", "Y")
	rec := newHandlerRecorder()
	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.FullMesh(nodes),
		Algorithm: &limitedTicker{period: 10, limit: 3, rec: rec},
		Seed:      1,
		LogOutput: io.Discard,
		Failures:  core.Schedule{{Node: nodes.ID("X"), At: 3, Until: 5}},
	})
	sim.Run()

	var fires []int64
	for _, e := range sim.Logger().Entries() {
		if e.Kind == "TIMER_FIRE" && e.Node == "X" {
			fires = append(fires, e.Time)
		}
	}
	if want := []int64{15, 25, 35}; !reflect.DeepEqual(fires, want) {
		t.Errorf("X timer fires at %v, want %v (timers set before the crash must be discarded)", fires, want)
	}
	if got := len(rec.get("X")); got != 3 {
		t.Errorf("X ran OnTick %d times, want 3", got)
	}
}

// arrivalOrder: every node except the sink sends its name to the sink at
// start; the sink records the order in which the messages are delivered.
type arrivalOrder struct{ sink core.NodeID }

func (a *arrivalOrder) OnStart(n *core.Node) {
	if n.ID() != a.sink {
		n.Send(a.sink, n.Name())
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
	nodes := core.NewNodes(names...)
	sink := nodes.ID("SINK")

	run := func() []string {
		sim := core.New(core.SimConfig{
			Nodes:     nodes,
			Topology:  topology.FullMesh(nodes),
			Algorithm: &arrivalOrder{sink: sink},
			Delay:     &core.FixedDelay{Min: 1, Max: 1},
			Seed:      1,
			LogOutput: io.Discard,
		})
		sim.Run()
		return order.Get(sim.Inspect(sink))
	}
	first := run()
	if len(first) != nodes.Len()-1 {
		t.Fatalf("sink received %d messages, want %d", len(first), nodes.Len()-1)
	}
	for i := 0; i < 30; i++ {
		if got := run(); !reflect.DeepEqual(first, got) {
			t.Fatalf("run %d delivered simultaneous messages in a different order:\n%v\nvs\n%v", i+1, first, got)
		}
	}
}

// chatter: every node forwards each message it receives to all neighbors up
// to a hop limit, producing many simultaneous and crossing messages.
type chatter struct{ hops int }

func (a *chatter) OnStart(n *core.Node) {
	for nb := range n.Neighbors() {
		n.Send(nb, a.hops)
	}
}

func (a *chatter) OnMessage(n *core.Node, msg core.Message) {
	if h := msg.Payload.(int); h > 0 {
		for nb := range n.Neighbors() {
			n.Send(nb, h-1)
		}
	}
}

func (a *chatter) OnTick(*core.Node) {}

// TestByzantineAdversaryActive: the initiator of a flood is Byzantine and
// silent, so nobody else may receive the value.
func TestByzantineAdversaryActive(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C", "D")
	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.FullMesh(nodes),
		Algorithm: &arrivalOrder{sink: nodes.ID("D")},
		Delay:     &core.FixedDelay{Min: 1, Max: 1},
		Seed:      1,
		LogOutput: io.Discard,
		Byzantine: &core.ByzantineConfig{
			Adversary:           adversary.Intercept(adversary.Silent{}),
			FixedByzantineNodes: nodes.IDs("A"),
		},
	})
	sim.Run()
	got := order.Get(sim.Inspect(nodes.ID("D")))
	for _, from := range got {
		if from == "A" {
			t.Fatalf("D received a message from the silent Byzantine node A: %v", got)
		}
	}
	if len(got) != 2 {
		t.Fatalf("D received %v, want exactly the messages of B and C", got)
	}
}

// aliasingAlgo shares one slice between its state and the messages it sends,
// then breaks the immutability rule in the way selected by `mode`.
type aliasingAlgo struct {
	sender  string // name
	mutator string // "sender": the sender modifies the slice after sending; "receiver": a receiver modifies it
}

func (a *aliasingAlgo) OnStart(n *core.Node) {
	if n.Name() != a.sender {
		return
	}
	s := []int{1, 2, 3}
	shared.Set(n, s)
	for nb := range n.Neighbors() {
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
			out = append(out, e.Node+": "+e.Details)
		}
	}
	return out
}

// TestPayloadIsolationCheck: with CheckPayloadIsolation enabled, a payload
// changed after the send or by a receiver is reported; with the check off,
// nothing is reported; a well-behaved algorithm produces no reports.
func TestPayloadIsolationCheck(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C")
	a, b, c := nodes.ID("A"), nodes.ID("B"), nodes.ID("C")
	cfg := func(algo core.Algorithm, check bool) core.SimConfig {
		return core.SimConfig{
			Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: algo,
			Delay: linkDelays{{a, b}: 3, {a, c}: 5},
			Seed:  1, LogOutput: io.Discard, CheckPayloadIsolation: check,
		}
	}
	// The sender modifies the shared slice at t=1, before both deliveries.
	sim := core.New(cfg(&aliasingAlgo{sender: "A", mutator: "sender"}, true))
	sim.Run()
	if got := payloadViolations(sim); len(got) != 2 {
		t.Errorf("sender mutation: got reports %v, want one per receiver", got)
	}

	// B modifies the payload at t=3; C receives the same object at t=5.
	sim = core.New(cfg(&aliasingAlgo{sender: "A", mutator: "receiver"}, true))
	sim.Run()
	got := payloadViolations(sim)
	// (C writes 42 again on a value that is already 42: no new change.)
	want := []string{"B: from=A reason=modified by receiver", "C: from=A reason=modified after send"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("receiver mutation: got %v, want %v", got, want)
	}

	// Check disabled: no reports even though the rule is broken.
	sim = core.New(cfg(&aliasingAlgo{sender: "A", mutator: "sender"}, false))
	sim.Run()
	if got := payloadViolations(sim); len(got) != 0 {
		t.Errorf("check disabled: got reports %v", got)
	}

	// Well-behaved algorithm: no reports.
	sim = core.New(cfg(&chatter{hops: 1}, true))
	sim.Run()
	if got := payloadViolations(sim); len(got) != 0 {
		t.Errorf("well-behaved algorithm: got reports %v", got)
	}
}

// TestMaxTimeHorizon: a node that ticks forever stops at the horizon,
// after processing exactly the events up to MaxTime.
func TestMaxTimeHorizon(t *testing.T) {
	nodes := core.NewNodes("A", "B")
	rec := newHandlerRecorder()
	sim := core.New(core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
		Algorithm: &foreverTicker{rec: rec, period: 7},
		LogOutput: io.Discard, MaxTime: 50,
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
	a.rec.add(n, "start")
	n.SetTimer(a.period)
}

func (a *foreverTicker) OnMessage(*core.Node, core.Message) {}

func (a *foreverTicker) OnTick(n *core.Node) {
	a.mu.Lock()
	a.now[n.ID()] += a.period
	at := a.now[n.ID()]
	a.mu.Unlock()
	a.rec.add(n, fmt.Sprintf("tick@%d", at))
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
		n.Send(a.sink, n.Name())
	}
}

func (a *lateSenders) OnMessage(n *core.Node, msg core.Message) {
	(&arrivalOrder{}).OnMessage(n, msg)
}

func (a *lateSenders) OnTick(n *core.Node) { n.Send(a.sink, n.Name()) }

// TestCanonicalOrder fixes the order of simultaneous events: messages
// created earlier first, then by sender in the order the nodes are declared
// (SimConfig.Nodes), not by name; a crash scheduled by the simulator comes
// before the node events of its instant.
func TestCanonicalOrder(t *testing.T) {
	// All four messages reach SINK at time 6. A and C send at time 1,
	// B and D at time 0. The nodes are declared in reverse alphabetical
	// order, so that declaration order and name order differ.
	nodes := core.NewNodes("SINK", "D", "C", "B", "A")
	sink, a, b, c, d := nodes.ID("SINK"), nodes.ID("A"), nodes.ID("B"), nodes.ID("C"), nodes.ID("D")
	delays := linkDelays{
		{a, sink}: 5, {c, sink}: 5,
		{b, sink}: 6, {d, sink}: 6,
	}
	sim := core.New(core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
		Algorithm: &lateSenders{sink: sink, late: map[core.NodeID]bool{a: true, c: true}},
		Delay:     delays, LogOutput: io.Discard,
	})
	sim.Run()
	v := order.Get(sim.Inspect(sink))
	if want := []string{"D", "B", "C", "A"}; !reflect.DeepEqual(v, want) {
		t.Errorf("arrival order = %v, want %v", v, want)
	}
	t.Run("crash_first", func(t *testing.T) {
		nodes := core.NewNodes("A", "B")
		rec := newHandlerRecorder()
		sim := core.New(core.SimConfig{
			Nodes: nodes, Topology: topology.FullMesh(nodes),
			// A's message and B's own timer both arrive at time 3.
			Algorithm: &lateSender{sender: "A", rec: rec},
			Delay:     &core.FixedDelay{Min: 3, Max: 3},
			LogOutput: io.Discard,
			Failures:  core.Schedule{{Node: nodes.ID("B"), At: 3}},
		})
		sim.Run()
		if got := rec.get("B"); len(got) != 1 || got[0] != "start" {
			t.Errorf("handlers on B = %v: the message and the timer due at the crash instant must be discarded", got)
		}
	})
}

// zeroDelay is a delay model that returns d for every message.
type zeroDelay struct{ d int64 }

func (z zeroDelay) Delay(_, _ core.NodeID, _ any) int64 { return z.d }

// TestDelaysAtLeastOne: a message is delivered at least one unit after it
// is sent, whatever the delay model returns, and so does a timer.
func TestDelaysAtLeastOne(t *testing.T) {
	nodes := core.NewNodes("A", "B")
	for _, d := range []int64{0, -3} {
		algo := &scripted{start: func(n *core.Node) {
			n.Broadcast("hi")
			n.SetTimer(d)
		}}
		sim := runScripted(nodes, algo, func(c *core.SimConfig) { c.Delay = zeroDelay{d} })
		for _, r := range sim.Logger().Records() {
			if (r.Kind == core.KindMsgSched || r.Kind == core.KindTimerSet) && r.At != r.Time+1 {
				t.Errorf("delay %d: %s at %d for t=%d, want %d", d, r.Kind, r.At, r.Time, r.Time+1)
			}
		}
	}
}

// TestConfigurationIsNotModified: building a simulator does not change the
// configuration it is given, so that a configuration can be shared: a run
// gives the same execution whatever was built from it before.
func TestConfigurationIsNotModified(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C")
	algo := &scripted{start: func(n *core.Node) { n.Broadcast("hi") }}
	for _, d := range []core.DelayModel{&core.FixedDelay{Min: 1, Max: 100}, &core.PerLinkDelay{Min: 1, Max: 100}} {
		cfg := core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: algo, Delay: d, Seed: 1, LogOutput: io.Discard}
		alone := signature(run(cfg))
		first := core.New(cfg)
		other := cfg
		other.Seed = 2
		core.New(other) // built from the same delay model, with another seed
		first.Run()
		if diff := firstDifference(alone, signature(first)); diff != "" {
			t.Errorf("%T: a run changed after another was built from its configuration: %s", d, diff)
		}
	}
}

// TestReplayWithAdversaryRefused: the adversary's choices are not in the
// decision record, so a replay of a run with an adversary is refused
// instead of becoming another execution.
func TestReplayWithAdversaryRefused(t *testing.T) {
	nodes := core.NewNodes("A", "B")
	cfg := core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: idleAlgo{}, LogOutput: io.Discard,
		Byzantine: &core.ByzantineConfig{Adversary: adversary.Intercept(adversary.Silent{})}}
	rec := run(cfg)
	d, err := core.DecisionsFrom(rec.Logger().Records())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Replay = d
	if err := cfg.Validate(); !errors.Is(err, core.ErrConfig) {
		t.Errorf("Validate = %v, want ErrConfig", err)
	}
}

// TestRunsOnce: a simulator runs once.
func TestRunsOnce(t *testing.T) {
	nodes := core.NewNodes("A")
	sim := run(core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: idleAlgo{}})
	defer func() {
		if recover() == nil {
			t.Error("a second Run did not panic")
		}
	}()
	sim.Run()
}

// TestByzantineNeedsAnAdversary: Byzantine nodes without an adversary to run
// them are an invalid configuration.
func TestByzantineNeedsAnAdversary(t *testing.T) {
	nodes := core.NewNodes("A", "B")
	for _, b := range []*core.ByzantineConfig{{FixedByzantineNodes: nodes.IDs("B")}, {ByzantineNodeRate: 0.5}} {
		cfg := core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: idleAlgo{}, Byzantine: b}
		if err := cfg.Validate(); !errors.Is(err, core.ErrConfig) {
			t.Errorf("%+v: Validate = %v", b, err)
		}
	}
}

// TestNoTextTraceByDefault: without LogOutput, nothing is printed.
func TestNoTextTraceByDefault(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	nodes := core.NewNodes("A", "B")
	run(core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: &scripted{start: func(n *core.Node) { n.Broadcast("hi") }}})
	os.Stdout = stdout
	w.Close()
	out, _ := io.ReadAll(r)
	if len(out) > 0 {
		t.Errorf("printed without LogOutput:\n%s", out)
	}
}
