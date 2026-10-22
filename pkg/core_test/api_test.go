package core_test

import (
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/topology"
)

// Tests of the API for algorithm writers (roadmap item C0): Now, typed state
// variables, Broadcast and Multicast, declared timers, and the simulator's view
// for oracles.

// scripted is an algorithm whose handlers are given as functions.
type scripted struct {
	start func(n *core.Node)
	msg   func(n *core.Node, m core.Message)
	tick  func(n *core.Node)
}

func (a *scripted) OnStart(n *core.Node) {
	if a.start != nil {
		a.start(n)
	}
}

func (a *scripted) OnMessage(n *core.Node, m core.Message) {
	if a.msg != nil {
		a.msg(n, m)
	}
}

func (a *scripted) OnTick(n *core.Node) {
	if a.tick != nil {
		a.tick(n)
	}
}

// journal records what handlers observe, per node name.
type journal struct {
	mu sync.Mutex
	m  map[string][]string
}

func (j *journal) add(n *core.Node, format string, args ...any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.m == nil {
		j.m = map[string][]string{}
	}
	j.m[n.Name()] = append(j.m[n.Name()], fmt.Sprintf("%d:", n.Now())+fmt.Sprintf(format, args...))
}

func (j *journal) get(name string) []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.m[name]...)
}

func runScripted(nodes core.Nodes, algo core.Algorithm, tweak func(*core.SimConfig)) *core.Simulator {
	cfg := core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: algo,
		Delay: &core.FixedDelay{Min: 1, Max: 1}, LogOutput: io.Discard, MaxTime: 1000,
	}
	if tweak != nil {
		tweak(&cfg)
	}
	sim := core.New(cfg)
	sim.Run()
	return sim
}

func expect(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// logOf returns the entries of the given kinds for the node with the given
// name ("" for the simulator), as "t kind details".
func logOf(sim *core.Simulator, name string, kinds ...string) []string {
	var out []string
	for _, e := range sim.Logger().Entries() {
		if e.Node != name {
			continue
		}
		for _, k := range kinds {
			if e.Kind == k {
				out = append(out, strings.TrimSpace(fmt.Sprintf("%d %s %s", e.Time, e.Kind, e.Details)))
			}
		}
	}
	return out
}

func TestNow(t *testing.T) {
	nodes := core.NewNodes("A", "B")
	j := &journal{}
	algo := &scripted{
		start: func(n *core.Node) {
			j.add(n, "start")
			if n.Name() == "A" {
				n.Send(nodes.ID("B"), "hi")
				n.SetTimer(7)
			}
		},
		msg:  func(n *core.Node, m core.Message) { j.add(n, "msg") },
		tick: func(n *core.Node) { j.add(n, "tick") },
	}
	runScripted(nodes, algo, func(c *core.SimConfig) {
		c.Delay = &core.FixedDelay{Min: 4, Max: 4}
		c.Failures = core.Schedule{{Node: nodes.ID("B"), At: 10, Until: 12}}
	})
	expect(t, "A", j.get("A"), []string{"0:start", "7:tick"})
	expect(t, "B", j.get("B"), []string{"0:start", "4:msg", "12:start"})
}

var (
	counter = core.NewVar[int]("counter")
	label   = core.NewVar[string]("label")
	seen    = core.NewVarWith("seen", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
	history = core.NewVarWith("history", func() []string { return nil })
)

func TestVars(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C")
	j := &journal{}
	algo := &scripted{
		start: func(n *core.Node) {
			j.add(n, "counter=%d has=%v label=%q", counter.Get(n), counter.Has(n), label.Get(n))
			counter.Set(n, counter.Get(n)+1)
			n.Broadcast("hello")
		},
		msg: func(n *core.Node, m core.Message) {
			seen.Get(n)[m.From] = true // in place, no Set
			counter.Set(n, counter.Get(n)+1)
		},
	}
	sim := runScripted(nodes, algo, func(c *core.SimConfig) {
		c.Failures = core.Schedule{{Node: nodes.ID("C"), At: 5, Until: 6}}
	})
	expect(t, "A at start", j.get("A"), []string{`0:counter=0 has=false label=""`})
	a := sim.Inspect(nodes.ID("A"))
	// Its start, then hello from B and C at 1, and from C again after
	// its restart at 6.
	expect(t, "counter", counter.Get(a), 4)
	expect(t, "seen", core.ByName(sim, seen.Get(a)), map[string]bool{"B": true, "C": true})
	expect(t, "label set", label.Has(a), false)
	// The restart cleared C's state; C counted only its new start.
	c := sim.Inspect(nodes.ID("C"))
	expect(t, "C counter", counter.Get(c), 1)
	expect(t, "C seen", seen.Has(c), false)
	// An oracle reading an unset variable gets the initial value,
	// without storing it.
	expect(t, "C history", history.Get(c), []string(nil))
	expect(t, "C history stored", history.Has(c), false)
	// Unknown node (NoNode, or a node of another, larger run): empty view.
	z := core.NewNodes("A", "B", "C", "Z").ID("Z")
	for _, id := range []core.NodeID{core.NoNode, z} {
		expect(t, "unknown exists", sim.Inspect(id).Exists(), false)
		expect(t, "unknown counter", counter.Get(sim.Inspect(id)), 0)
	}
}

// otherCounter has the name of counter, but is another variable.
var otherCounter = core.NewVar[string]("counter")

// TestVarsByDeclaration: each declaration is a variable of its own, even
// with the name (and another type) of another one.
func TestVarsByDeclaration(t *testing.T) {
	var got int
	algo := &scripted{start: func(n *core.Node) {
		counter.Set(n, 7)
		otherCounter.Set(n, "seven")
		got = counter.Get(n)
	}}
	runScripted(core.NewNodes("A"), algo, nil)
	expect(t, "counter", got, 7)
}

// TestOutputsByName: two declarations of an output with the same name are
// the same output, and must agree on its type and semantics.
func TestOutputsByName(t *testing.T) {
	core.NewOutput[string]("api_test_out", core.Once)
	core.NewOutput[string]("api_test_out", core.Once) // the same output again
	for _, redeclare := range []func(){
		func() { core.NewOutput[int]("api_test_out", core.Once) },
		func() { core.NewOutput[string]("api_test_out", core.Current) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("a conflicting declaration of an output did not panic")
				}
			}()
			redeclare()
		}()
	}
}

func TestBroadcastMulticast(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C", "D", "E")
	skip := nodes.IDs("C", "E")
	algo := &scripted{start: func(n *core.Node) {
		if n.Name() != "A" {
			return
		}
		n.Broadcast("all")
		n.Broadcast("but-B", nodes.ID("B"))
		n.Broadcast("but-C-E", skip...)
		n.Multicast("quorum", nodes.IDs("D", "B")...)
	}}
	// A ring: A's neighbours are B and E.
	ring := topology.Ring(nodes)
	sim := runScripted(nodes, algo, func(c *core.SimConfig) {
		c.Topology = ring
		c.Algorithm = algo
	})
	got := logOf(sim, "A", "MSG_SEND", "MSG_DROP")
	want := []string{
		"0 MSG_SEND to=B payload=all", "0 MSG_SEND to=E payload=all",
		"0 MSG_SEND to=E payload=but-B",
		"0 MSG_SEND to=B payload=but-C-E",
		"0 MSG_SEND to=D payload=quorum", // D is not a neighbour: dropped
		"0 MSG_SEND to=B payload=quorum",
	}
	expect(t, "sends of A", got, want)
	expect(t, "drops at D", logOf(sim, "D", "MSG_DROP"), []string{"0 MSG_DROP from=A reason=not a neighbor"})
}

// nodesAB are the nodes of the tests that need them outside the test
// function (in a table of cases).
var nodesAB = core.NewNodes("A", "B")

var (
	tA = core.NewTimer("a")
	tB = core.NewTimer("b")
)

// timerScript runs on node A only; the others idle.
func timerScript(j *journal, start func(n *core.Node), tick func(n *core.Node)) *scripted {
	return &scripted{
		start: func(n *core.Node) {
			if n.Name() == "A" {
				start(n)
			}
		},
		tick: func(n *core.Node) {
			if n.Name() != "A" {
				return
			}
			name := "anon"
			switch {
			case tA.Fired(n):
				name = "a"
			case tB.Fired(n):
				name = "b"
			}
			j.add(n, "%s pendingA=%v", name, tA.Pending(n))
			if tick != nil {
				tick(n)
			}
		},
	}
}

func TestTimers(t *testing.T) {
	cases := []struct {
		name    string
		start   func(n *core.Node)
		tick    func(n *core.Node)
		tweak   func(*core.SimConfig)
		want    []string
		wantLog []string // TIMER_DISCARD entries of A
	}{
		{
			name:  "two timers and an anonymous one",
			start: func(n *core.Node) { tA.Start(n, 5); tB.Start(n, 3); n.SetTimer(4) },
			want:  []string{"3:b pendingA=true", "4:anon pendingA=true", "5:a pendingA=false"},
		},
		{
			name: "start resets a pending timer",
			start: func(n *core.Node) {
				tA.Start(n, 10)
				tB.Start(n, 4)
			},
			tick: func(n *core.Node) {
				if tB.Fired(n) {
					tA.Start(n, 10) // due at 10 → now due at 14
				}
			},
			want:    []string{"4:b pendingA=true", "14:a pendingA=false"},
			wantLog: []string{"10 TIMER_DISCARD reason=reset timer=a"},
		},
		{
			name: "stop",
			start: func(n *core.Node) {
				tA.Start(n, 10)
				tB.Start(n, 4)
			},
			tick: func(n *core.Node) {
				if tB.Fired(n) {
					tA.Stop(n)
					if tA.Pending(n) {
						panic("stopped timer still pending")
					}
				}
			},
			want:    []string{"4:b pendingA=true"}, // recorded before Stop
			wantLog: []string{"10 TIMER_DISCARD reason=stopped timer=a"},
		},
		{
			name:  "every, stopped by its own handler after three rounds",
			start: func(n *core.Node) { tA.Every(n, 5) },
			tick: func(n *core.Node) {
				if tA.Fired(n) && n.Now() == 15 {
					tA.Stop(n)
				}
			},
			want: []string{"5:a pendingA=true", "10:a pendingA=true", "15:a pendingA=true"},
		},
		{
			name:  "every, period changed by its own handler",
			start: func(n *core.Node) { tA.Every(n, 5) },
			tick: func(n *core.Node) {
				switch n.Now() {
				case 10:
					tA.Every(n, 2)
				case 14:
					tA.Stop(n)
				}
			},
			want: []string{"5:a pendingA=true", "10:a pendingA=true", "12:a pendingA=true", "14:a pendingA=true"},
		},
		{
			name:  "one-shot rearmed by its own handler",
			start: func(n *core.Node) { tA.Start(n, 3) },
			tick: func(n *core.Node) {
				if n.Now() < 9 {
					tA.Start(n, 3)
				}
			},
			want: []string{"3:a pendingA=false", "6:a pendingA=false", "9:a pendingA=false"},
		},
		{
			name: "a crash cancels every timer",
			start: func(n *core.Node) {
				if n.Now() == 0 {
					tA.Start(n, 5)  // due during the crash
					tB.Start(n, 30) // due after the restart
					return
				}
				// After the restart (t=20) no timer is pending.
				if tA.Pending(n) || tB.Pending(n) {
					panic("timers survived the crash")
				}
				tA.Start(n, 2)
			},
			tweak: func(c *core.SimConfig) {
				c.Failures = core.Schedule{{Node: nodesAB.ID("A"), At: 3, Until: 20}}
			},
			want: []string{"22:a pendingA=false"},
			wantLog: []string{
				"5 TIMER_DISCARD reason=node crashed timer=a",
				"30 TIMER_DISCARD reason=set before restart timer=b",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			j := &journal{}
			sim := runScripted(nodesAB, timerScript(j, tc.start, tc.tick), tc.tweak)
			expect(t, "ticks of A", j.get("A"), tc.want)
			expect(t, "discarded timers of A", logOf(sim, "A", "TIMER_DISCARD"), tc.wantLog)
		})
	}
}

func TestTimerNamesInLog(t *testing.T) {
	j := &journal{}
	sim := runScripted(core.NewNodes("A"), timerScript(j, func(n *core.Node) {
		tA.Start(n, 2)
		n.SetTimer(3)
	}, nil), nil)
	expect(t, "log", logOf(sim, "A", "TIMER_SET", "TIMER_FIRE"), []string{
		"0 TIMER_SET fireAt=2 timer=a", "0 TIMER_SET fireAt=3",
		"2 TIMER_FIRE timer=a", "3 TIMER_FIRE",
	})
}

func TestSimulatorView(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C", "D")
	sim := runScripted(nodes, idleAlgo{}, func(c *core.SimConfig) {
		c.Failures = core.Schedule{{Node: nodes.ID("A"), At: 2}, {Node: nodes.ID("B"), At: 2, Until: 4}}
		c.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: nodes.IDs("C"),
			Adversary: adversary.Intercept(adversary.Silent{})}
	})
	type row struct {
		crashed, byz, up, correct bool
		restarts                  uint64
	}
	got := map[string]row{}
	// Z: a node of another, larger run, unknown to this one; and NoNode.
	z := core.NewNodes("A", "B", "C", "D", "Z").ID("Z")
	for _, id := range append(nodes.All(), z, core.NoNode) {
		name := sim.Name(id)
		if id == z {
			name = "Z"
		}
		got[name] = row{sim.IsCrashed(id), sim.IsByzantine(id), sim.IsUp(id), sim.IsCorrect(id), sim.RestartCount(id)}
	}
	// B crashed and recovered: up at the end, but not correct.
	expect(t, "view", got, map[string]row{
		"A": {true, false, false, false, 0},
		"B": {false, false, true, false, 1},
		"C": {false, true, false, false, 0},
		"D": {false, false, true, true, 0},
		"Z": {false, false, false, false, 0},
		"-": {false, false, false, false, 0},
	})
}

// ── Outputs, notes, stop conditions, marks (C1b) ─────────────────────────────

var (
	slot  = core.NewOutput[int]("slot", core.Once)
	trail = core.NewOutput[string]("trail", core.Sequence)
	mood  = core.NewOutput[string]("mood", core.Current)
)

func TestOutputs(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C")
	algo := &scripted{
		start: func(n *core.Node) {
			mood.Emit(n, "calm")
			if n.Name() == "A" {
				n.Broadcast("v")
				slot.EmitFor(n, "s1", 7)
				slot.EmitFor(n, "s2", 8)
			}
		},
		msg: func(n *core.Node, m core.Message) {
			slot.Emit(n, 1)
			n.Note("got %v from %s", m.Payload, n.NameOf(m.From))
			trail.Emit(n, "x")
			trail.Emit(n, "y")
			mood.Emit(n, "busy")
		},
	}
	sim := runScripted(nodes, algo, nil)
	b := nodes.ID("B")
	expect(t, "slot", core.ByName(sim, slot.Last(sim)), map[string]int{"B": 1, "C": 1})
	expect(t, "slot s2", core.ByName(sim, slot.LastFor(sim, "s2")), map[string]int{"A": 8})
	expect(t, "mood", core.ByName(sim, mood.Last(sim)), map[string]string{"A": "calm", "B": "busy", "C": "busy"})
	expect(t, "trail of B", trail.Values(sim, b), []string{"x", "y"})
	var emissions []string
	for _, e := range sim.Emissions(b) {
		emissions = append(emissions, fmt.Sprintf("%d %s %s %v", e.Time, e.Name, e.Instance, e.Value))
	}
	expect(t, "emissions of B", emissions, []string{"0 mood  calm", "1 slot  1", "1 trail  x", "1 trail  y", "1 mood  busy"})
	expect(t, "violations", len(sim.Violations()), 0)
	expect(t, "trace of B", logOf(sim, "B", "OUTPUT", "NOTE"), []string{
		"0 OUTPUT mood=calm", "1 OUTPUT slot=1", "1 NOTE got v from A",
		"1 OUTPUT trail=x", "1 OUTPUT trail=y", "1 OUTPUT mood=busy",
	})
	expect(t, "semantics", fmt.Sprint(slot.Semantics(), trail.Semantics(), mood.Semantics()), "once sequence current")
}

func TestOutputViolations(t *testing.T) {
	algo := &scripted{start: func(n *core.Node) {
		slot.Emit(n, 1)
		slot.Emit(n, 2)         // Once: twice
		slot.EmitFor(n, "i", 1) // other instances are independent
		slot.EmitFor(n, "j", 1)
		slot.EmitFor(n, "j", 2) // twice for instance j
		trail.Emit(n, "a")      // Sequence and Current: no constraint
		trail.Emit(n, "a")
		mood.Emit(n, "x")
		mood.Emit(n, "x")
	}}
	sim := runScripted(core.NewNodes("A"), algo, nil)
	var got []string
	for _, v := range sim.Violations() {
		got = append(got, v.Text)
	}
	expect(t, "violations", got, []string{
		"slot output more than once",
		"slot output more than once (instance j)",
	})
	expect(t, "trace", len(logOf(sim, "A", "VIOLATION")), 2)
}

func TestStopOnRequest(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C")
	// Each node ticks every 3; A asks to stop at 6, B at 9; C at 3,
	// but C restarts at 7 (clearing its request) and asks again at 13.
	algo := &scripted{
		start: func(n *core.Node) { n.SetTimer(3) },
		tick: func(n *core.Node) {
			switch {
			case n.Name() == "A" && n.Now() == 6, n.Name() == "B" && n.Now() == 9,
				n.Name() == "C" && (n.Now() == 3 || n.Now() == 13):
				n.RequestStop()
			}
			n.SetTimer(3)
		},
	}
	sim := runScripted(nodes, algo, func(c *core.SimConfig) {
		c.StopOnRequest = true
		c.Failures = core.Schedule{{Node: nodes.ID("C"), At: 5, Until: 7}}
	})
	recs := sim.Logger().Records()
	end := recs[len(recs)-1]
	expect(t, "end", fmt.Sprintf("%v %d %s", end.Kind, end.Time, end.Text), "SIM_END 13 every node requested it")
	for _, r := range recs {
		if r.Time > 13 {
			t.Fatalf("event after the stop: %+v", r)
		}
	}
}

func TestStopWhenAndMarks(t *testing.T) {
	nodes := core.NewNodes("A", "B")
	b := nodes.ID("B")
	algo := &scripted{
		start: func(n *core.Node) { tA.Every(n, 2) },
		tick:  func(n *core.Node) { mood.Emit(n, fmt.Sprint(n.Now())) },
	}
	sim := runScripted(nodes, algo, func(c *core.SimConfig) {
		c.StopWhen = func(s *core.Simulator) bool { return len(mood.Values(s, b)) >= 4 }
		c.Marks = []core.Mark{{Time: 4, Label: "attack"}, {Time: 0, Label: "warm-up"}, {Time: 50, Label: "never"}}
	})
	expect(t, "outputs of B", len(sim.Emissions(b)), 4)
	var marks []string
	for _, r := range sim.Logger().Records() {
		if r.Kind == core.KindMark {
			marks = append(marks, fmt.Sprintf("%d %s", r.Time, r.Name))
		}
	}
	expect(t, "marks", marks, []string{"0 warm-up", "4 attack"})
	recs := sim.Logger().Records()
	// 2 starts, 2 marks, 4 ticks of each node
	expect(t, "end", recs[len(recs)-1].Details(sim.Nodes()), "steps=12 stopped: StopWhen")
}

// ── Random streams (C2) ──────────────────────────────────────────────────────

// randomWalker: every node draws from n.Rand at start and at each tick, and
// sends its draws around.
type randomWalker struct {
	j     *journal
	extra map[string]int // draws to waste at start, per node name
}

func (a *randomWalker) OnStart(n *core.Node) {
	for i := 0; i < a.extra[n.Name()]; i++ {
		n.Rand().Uint64()
	}
	a.j.add(n, "%d", n.Rand().IntN(1000))
	n.SetTimer(1 + n.Rand().Int64N(5))
}

func (a *randomWalker) OnMessage(*core.Node, core.Message) {}

func (a *randomWalker) OnTick(n *core.Node) {
	v := n.Rand().IntN(1000)
	a.j.add(n, "%d", v)
	n.Broadcast(v)
	if n.Now() < 20 {
		n.SetTimer(1 + n.Rand().Int64N(5))
	}
}

func TestNodeRand(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C", "D")
	run := func(seed int64, rep int, extra map[string]int) (*journal, *core.Simulator) {
		j := &journal{}
		sim := runScripted(nodes, &randomWalker{j: j, extra: extra}, func(c *core.SimConfig) {
			c.Seed, c.Replication, c.Delay = seed, rep, &core.SeededDelay{Min: 1, Max: 9}
			c.Failures = &core.FailureConfig{NodeFailureRate: 0.5, FailureDurationMin: 3, FailureDurationMax: 6, FirstFailureAfter: 2}
		})
		return j, sim
	}
	base, baseSim := run(1, 0, nil)
	if fmt.Sprint(base.get("A")) == fmt.Sprint(base.get("B")) {
		t.Errorf("nodes A and B drew the same numbers: %v", base.get("A"))
	}
	other, _ := run(1, 1, nil)
	if fmt.Sprint(other.get("A")) == fmt.Sprint(base.get("A")) {
		t.Errorf("another replication drew the same numbers")
	}
	// Node A draws more: only A's own draws change; B's draws, the failure
	// schedule and the delays of B's messages do not.
	wasteful, wSim := run(1, 0, map[string]int{"A": 3})
	if fmt.Sprint(wasteful.get("A")) == fmt.Sprint(base.get("A")) {
		t.Errorf("A's extra draws changed nothing")
	}
	expect(t, "B's first draw", wasteful.get("B")[0], base.get("B")[0])
	expect(t, "failure schedule", scheduleOf(wSim), scheduleOf(baseSim))
}

// TestStreamsIsolateComponents: the failure schedule and the Byzantine nodes
// do not depend on the delay model (they used to share one generator).
func TestStreamsIsolateComponents(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C", "D", "E", "F")
	var want string
	for i, d := range []core.DelayModel{&core.FixedDelay{Min: 1, Max: 5}, &core.PerLinkDelay{Min: 1, Max: 5}, &core.SeededDelay{Min: 1, Max: 5}} {
		sim := runScripted(nodes, idleAlgo{}, func(c *core.SimConfig) {
			c.Seed, c.Delay = 4, d
			c.Failures = &core.FailureConfig{NodeFailureRate: 0.5, LinkFailureRate: 0.2, FailureDurationMin: 3, FailureDurationMax: 9, FirstFailureAfter: 2}
			c.Byzantine = &core.ByzantineConfig{ByzantineNodeRate: 0.34, Adversary: adversary.Intercept(adversary.Silent{})}
		})
		got := scheduleOf(sim) + fmt.Sprint(logOf(sim, "", "NODE_BYZANTINE"))
		var byz []string
		for _, id := range nodes.All() {
			if sim.IsByzantine(id) {
				byz = append(byz, sim.Name(id))
			}
		}
		got += fmt.Sprint(byz)
		if i == 0 {
			want = got
		} else if got != want {
			t.Errorf("delay model %T changed the failures or the Byzantine nodes:\n%s\nvs\n%s", d, got, want)
		}
	}
}

func scheduleOf(sim *core.Simulator) string {
	var b strings.Builder
	for _, r := range sim.Logger().Records() {
		if r.Kind == core.KindSchedule {
			b.WriteString(r.Details(sim.Nodes()) + "; ")
		}
	}
	return b.String()
}

// ── Stable storage ───────────────────────────────────────────────────────────

var (
	durable  = core.NewStableVar[int]("durable")
	journalS = core.NewStableVarWith("journal", func() []string { return nil })
)

// TestStableVars: stable variables survive a crash and the clean restart,
// volatile ones do not; both read the same way.
func TestStableVars(t *testing.T) {
	j := &journal{}
	algo := &scripted{start: func(n *core.Node) {
		j.add(n, "durable=%d counter=%d journal=%v", durable.Get(n), counter.Get(n), journalS.Get(n))
		durable.Set(n, durable.Get(n)+1)
		counter.Set(n, counter.Get(n)+1)
		journalS.Set(n, append(journalS.Get(n), fmt.Sprint("start@", n.Now())))
	}}
	nodes := core.NewNodes("A", "B")
	a := nodes.ID("A")
	sim := runScripted(nodes, algo, func(c *core.SimConfig) {
		c.Failures = core.Schedule{{Node: a, At: 5, Until: 10}, {Node: nodes.ID("B"), At: 5}}
	})
	expect(t, "A", j.get("A"), []string{
		"0:durable=0 counter=0 journal=[]",
		"10:durable=1 counter=0 journal=[start@0]",
	})
	expect(t, "stable read by an oracle", durable.Get(sim.Inspect(a)), 2)
	expect(t, "volatile read by an oracle", counter.Get(sim.Inspect(a)), 1)
	expect(t, "stable is stable", durable.Stable() && !counter.Stable(), true)
}

// TestStopOnRequestNeedsALiveNode: when every node is crashed, no live
// node has asked to stop, and the run goes on.
func TestStopOnRequestNeedsALiveNode(t *testing.T) {
	nodes := core.NewNodes("A", "B")
	algo := &scripted{start: func(n *core.Node) { n.SetTimer(4) }, tick: func(n *core.Node) { n.SetTimer(4) }}
	sim := runScripted(nodes, algo, func(c *core.SimConfig) {
		c.StopOnRequest = true
		c.MaxTime = 20
		c.Failures = core.Schedule{{Node: nodes.ID("A"), At: 3, Until: 10}, {Node: nodes.ID("B"), At: 3, Until: 10}}
	})
	expect(t, "end", fmt.Sprintf("%d %s", sim.Time(), sim.EndReason()), "18 max time")
}

// TestStoppedTimerDoesNotFire: a timer stopped before it comes due is
// discarded, and says why.
func TestStoppedTimerDoesNotFire(t *testing.T) {
	tm := core.NewTimer("t")
	algo := &scripted{
		start: func(n *core.Node) { tm.Start(n, 5); tm.Stop(n) },
		tick:  func(n *core.Node) { t.Errorf("%s: timer fired at %d", n.Name(), n.Now()) },
	}
	sim := runScripted(core.NewNodes("A"), algo, nil)
	expect(t, "discards", recordsOf(sim, core.KindTimerDiscard), []string{"5 reason=stopped timer=t"})
}

// TestInitialValueIsKept: the initial value of a variable (NewVarWith) is
// stored on first read, so that updating it in place is kept.
func TestInitialValueIsKept(t *testing.T) {
	seen := core.NewVarWith("seen_counts", func() map[string]int { return map[string]int{} })
	var got int
	algo := &scripted{
		start: func(n *core.Node) { seen.Get(n)["x"]++; n.SetTimer(1) },
		tick:  func(n *core.Node) { got = seen.Get(n)["x"] },
	}
	runScripted(core.NewNodes("A"), algo, nil)
	expect(t, "x after an update in place", got, 1)
}

// TestStreamsPerNode: each node has its own random stream, keyed by its
// name: two nodes draw differently, and a node draws the same wherever it
// is in the list of nodes.
func TestStreamsPerNode(t *testing.T) {
	draws := func(nodes core.Nodes) map[string]int {
		out := map[string]int{}
		algo := &scripted{start: func(n *core.Node) { out[n.Name()] = n.Rand().IntN(1 << 30) }}
		runScripted(nodes, algo, func(c *core.SimConfig) { c.Seed = 5 })
		return out
	}
	a := draws(core.NewNodes("A", "B", "C"))
	if a["A"] == a["B"] || a["B"] == a["C"] {
		t.Errorf("nodes share a stream: %v", a)
	}
	b := draws(core.NewNodes("C", "A", "B"))
	expect(t, "draws with the nodes in another order", b, a)
}

// TestVarOfInterfaceType: a variable of interface type can hold nil, and
// reads it back as nil.
func TestVarOfInterfaceType(t *testing.T) {
	v := core.NewVar[any]("any_value")
	var got any = "unset"
	algo := &scripted{
		start: func(n *core.Node) { v.Set(n, nil); n.SetTimer(1) },
		tick:  func(n *core.Node) { got = v.Get(n) },
	}
	runScripted(core.NewNodes("A"), algo, nil)
	expect(t, "value", got, nil)
}

// TestRestarted: a node knows whether a start is its first or a restart
// after a crash.
func TestRestarted(t *testing.T) {
	nodes := core.NewNodes("A")
	j := &journal{}
	algo := &scripted{start: func(n *core.Node) { j.add(n, "restarted=%v", n.Restarted()) }}
	runScripted(nodes, algo, func(c *core.SimConfig) {
		c.Failures = core.Schedule{{Node: nodes.ID("A"), At: 2, Until: 5}}
	})
	expect(t, "starts", j.get("A"), []string{"0:restarted=false", "5:restarted=true"})
}

// TestSendToNoNode: a message to an ID that names no node of the run (an
// unset NodeID, a node of another run) is dropped, and the trace says so.
func TestSendToNoNode(t *testing.T) {
	nodes := core.NewNodes("A", "B")
	other := core.Numbered("X", 5).ID("X4")
	algo := &scripted{start: func(n *core.Node) {
		if n.Name() == "A" {
			n.Send(core.NoNode, "lost")
			n.Send(other, "lost")
		}
	}}
	sim := runScripted(nodes, algo, nil)
	var reasons []string
	for _, r := range sim.Logger().Records() {
		if r.Kind == core.KindMsgDrop {
			reasons = append(reasons, r.Text)
		}
	}
	expect(t, "drops", reasons, []string{"no such node", "no such node"})
}

// TestOutputInstances: the values of each instance of an output are kept
// apart (EmitFor, LastFor, ValuesFor), and Values reads the single
// instance.
func TestOutputInstances(t *testing.T) {
	out := core.NewOutput[int]("api_test_instances", core.Sequence)
	algo := &scripted{start: func(n *core.Node) {
		out.Emit(n, 1)
		out.EmitFor(n, "x", 10)
		out.EmitFor(n, "x", 11)
	}}
	nodes := core.NewNodes("A")
	sim := runScripted(nodes, algo, nil)
	a := nodes.ID("A")
	expect(t, "Values", out.Values(sim, a), []int{1})
	expect(t, "ValuesFor x", out.ValuesFor(sim, a, "x"), []int{10, 11})
	expect(t, "LastFor x", out.LastFor(sim, "x")[a], 11)
}
