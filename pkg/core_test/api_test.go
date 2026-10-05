package core_test

import (
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"

	"diasim/pkg/adversary"
	"diasim/pkg/core"
	"diasim/pkg/topology"
)

// Tests of the API for algorithm writers (roadmap item C0): Now, typed state
// variables, Broadcast and Multicast, declared timers, and the simulator's view
// for oracles. Every test runs in both engines.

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

// journal records what handlers observe, per node (handlers of different
// nodes run concurrently in the parallel engine).
type journal struct {
	mu sync.Mutex
	m  map[core.NodeID][]string
}

func (j *journal) add(n *core.Node, format string, args ...any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.m == nil {
		j.m = map[core.NodeID][]string{}
	}
	j.m[n.ID()] = append(j.m[n.ID()], fmt.Sprintf("%d:", n.Now())+fmt.Sprintf(format, args...))
}

func (j *journal) get(id core.NodeID) []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.m[id]...)
}

func runScripted(mode core.ExecutionMode, ids []core.NodeID, algo core.Algorithm, tweak func(*core.SimConfig)) *core.Simulator {
	cfg := core.SimConfig{
		Nodes: ids, Topology: topology.FullMesh(ids), Algorithm: algo,
		Delay: &core.FixedDelay{Min: 1, Max: 1}, LogOutput: io.Discard, Mode: mode, MaxTime: 1000,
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

// logOf returns the entries of the given kinds for node id, as "t kind details".
func logOf(sim *core.Simulator, id core.NodeID, kinds ...string) []string {
	var out []string
	for _, e := range sim.Logger().Entries() {
		if e.NodeID != id {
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
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			ids := nodeIDs("A", "B")
			j := &journal{}
			algo := &scripted{
				start: func(n *core.Node) {
					j.add(n, "start")
					if n.ID() == "A" {
						n.Send("B", "hi")
						n.SetTimer(7)
					}
				},
				msg:  func(n *core.Node, m core.Message) { j.add(n, "msg") },
				tick: func(n *core.Node) { j.add(n, "tick") },
			}
			runScripted(mode, ids, algo, func(c *core.SimConfig) {
				c.Delay = &core.FixedDelay{Min: 4, Max: 4}
				c.ScheduledCrashes = map[core.NodeID]int64{"B": 10}
				c.ScheduledRecoveries = map[core.NodeID]int64{"B": 12}
			})
			expect(t, "A", j.get("A"), []string{"0:start", "7:tick"})
			expect(t, "B", j.get("B"), []string{"0:start", "4:msg", "12:start"})
		})
	}
}

var (
	counter = core.NewVar[int]("counter")
	label   = core.NewVar[string]("label")
	seen    = core.NewVarWith("seen", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
	history = core.NewVarWith("history", func() []string { return nil })
)

func TestVars(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			ids := nodeIDs("A", "B", "C")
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
			sim := runScripted(mode, ids, algo, func(c *core.SimConfig) {
				c.ScheduledCrashes = map[core.NodeID]int64{"C": 5}
				c.ScheduledRecoveries = map[core.NodeID]int64{"C": 6}
			})
			expect(t, "A at start", j.get("A"), []string{`0:counter=0 has=false label=""`})
			a := sim.Inspect("A")
			// Its start, then hello from B and C at 1, and from C again after
			// its restart at 6.
			expect(t, "counter", counter.Get(a), 4)
			expect(t, "seen", seen.Get(a), map[core.NodeID]bool{"B": true, "C": true})
			expect(t, "label set", label.Has(a), false)
			// The restart cleared C's state; C counted only its new start.
			expect(t, "C counter", counter.Get(sim.Inspect("C")), 1)
			expect(t, "C seen", seen.Has(sim.Inspect("C")), false)
			// An oracle reading an unset variable gets the initial value,
			// without storing it.
			expect(t, "C history", history.Get(sim.Inspect("C")), []string(nil))
			expect(t, "C history stored", history.Has(sim.Inspect("C")), false)
			// Unknown node: empty view.
			expect(t, "unknown exists", sim.Inspect("Z").Exists(), false)
			expect(t, "unknown counter", counter.Get(sim.Inspect("Z")), 0)
		})
	}
}

func TestVarTypeMismatchPanics(t *testing.T) {
	ids := nodeIDs("A")
	var msg any
	algo := &scripted{start: func(n *core.Node) {
		defer func() { msg = recover() }()
		core.NewVar[string]("counter").Set(n, "not an int")
		counter.Get(n)
	}}
	runScripted(core.ModeSequential, ids, algo, nil)
	if s, _ := msg.(string); !strings.Contains(s, `"counter" holds a string, not a int`) {
		t.Errorf("panic = %v", msg)
	}
}

func TestBroadcastMulticast(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			ids := nodeIDs("A", "B", "C", "D", "E")
			skip := []core.NodeID{"C", "E"}
			algo := &scripted{start: func(n *core.Node) {
				if n.ID() != "A" {
					return
				}
				n.Broadcast("all")
				n.Broadcast("but-B", "B")
				n.Broadcast("but-C-E", skip...)
				n.Multicast("quorum", "D", "B")
			}}
			// A ring: A's neighbours are B and E.
			ring := topology.Ring(ids)
			sim := runScripted(mode, ids, algo, func(c *core.SimConfig) {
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
		})
	}
}

var (
	tA = core.NewTimer("a")
	tB = core.NewTimer("b")
)

// timerScript runs on node A only; the others idle.
func timerScript(j *journal, start func(n *core.Node), tick func(n *core.Node)) *scripted {
	return &scripted{
		start: func(n *core.Node) {
			if n.ID() == "A" {
				start(n)
			}
		},
		tick: func(n *core.Node) {
			if n.ID() != "A" {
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
			wantLog: []string{"10 TIMER_DISCARD reason=restarted timer=a"},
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
				c.ScheduledCrashes = map[core.NodeID]int64{"A": 3}
				c.ScheduledRecoveries = map[core.NodeID]int64{"A": 20}
			},
			want: []string{"22:a pendingA=false"},
			wantLog: []string{
				"5 TIMER_DISCARD reason=node crashed timer=a",
				"30 TIMER_DISCARD reason=set before restart timer=b",
			},
		},
	}
	for _, tc := range cases {
		for _, mode := range bothModes {
			t.Run(tc.name+"/"+string(mode), func(t *testing.T) {
				j := &journal{}
				sim := runScripted(mode, nodeIDs("A", "B"), timerScript(j, tc.start, tc.tick), tc.tweak)
				expect(t, "ticks of A", j.get("A"), tc.want)
				expect(t, "discarded timers of A", logOf(sim, "A", "TIMER_DISCARD"), tc.wantLog)
			})
		}
	}
}

func TestTimerNamesInLog(t *testing.T) {
	j := &journal{}
	sim := runScripted(core.ModeSequential, nodeIDs("A"), timerScript(j, func(n *core.Node) {
		tA.Start(n, 2)
		n.SetTimer(3)
	}, nil), nil)
	expect(t, "log", logOf(sim, "A", "TIMER_SET", "TIMER_FIRE"), []string{
		"0 TIMER_SET fireAt=2 timer=a", "0 TIMER_SET fireAt=3",
		"2 TIMER_FIRE timer=a", "3 TIMER_FIRE",
	})
}

func TestSimulatorView(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			ids := nodeIDs("A", "B", "C", "D")
			sim := runScripted(mode, ids, idleAlgo{}, func(c *core.SimConfig) {
				c.ScheduledCrashes = map[core.NodeID]int64{"A": 2, "B": 2}
				c.ScheduledRecoveries = map[core.NodeID]int64{"B": 4}
				c.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: []core.NodeID{"C"},
					Adversary: adversary.Intercept(adversary.Silent{})}
			})
			type row struct {
				crashed, byz, correct bool
				restarts              uint64
			}
			got := map[core.NodeID]row{}
			for _, id := range append(ids, "Z") {
				got[id] = row{sim.IsCrashed(id), sim.IsByzantine(id), sim.IsCorrect(id), sim.RestartCount(id)}
			}
			expect(t, "view", got, map[core.NodeID]row{
				"A": {true, false, false, 0},
				"B": {false, false, true, 1},
				"C": {false, true, false, 0},
				"D": {false, false, true, 0},
				"Z": {false, false, false, 0},
			})
		})
	}
}

// ── Outputs, notes, stop conditions, marks (C1b) ─────────────────────────────

var (
	slot  = core.NewOutput[int]("slot", core.Once)
	trail = core.NewOutput[string]("trail", core.Sequence)
	mood  = core.NewOutput[string]("mood", core.Current)
)

func TestOutputs(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			ids := nodeIDs("A", "B", "C")
			algo := &scripted{
				start: func(n *core.Node) {
					mood.Emit(n, "calm")
					if n.ID() == "A" {
						n.Broadcast("v")
						slot.EmitFor(n, "s1", 7)
						slot.EmitFor(n, "s2", 8)
					}
				},
				msg: func(n *core.Node, m core.Message) {
					slot.Emit(n, 1)
					n.Note("got %v from %s", m.Payload, m.From)
					trail.Emit(n, "x")
					trail.Emit(n, "y")
					mood.Emit(n, "busy")
				},
			}
			sim := runScripted(mode, ids, algo, nil)
			expect(t, "slot", slot.Last(sim), map[core.NodeID]int{"B": 1, "C": 1})
			expect(t, "slot s2", slot.LastFor(sim, "s2"), map[core.NodeID]int{"A": 8})
			expect(t, "mood", mood.Last(sim), map[core.NodeID]string{"A": "calm", "B": "busy", "C": "busy"})
			expect(t, "trail of B", trail.Values(sim, "B"), []string{"x", "y"})
			var b []string
			for _, e := range sim.Emissions("B") {
				b = append(b, fmt.Sprintf("%d %s %s %v", e.Time, e.Name, e.Instance, e.Value))
			}
			expect(t, "emissions of B", b, []string{"0 mood  calm", "1 slot  1", "1 trail  x", "1 trail  y", "1 mood  busy"})
			expect(t, "violations", len(sim.Violations()), 0)
			expect(t, "trace of B", logOf(sim, "B", "OUTPUT", "NOTE"), []string{
				"0 OUTPUT mood=calm", "1 OUTPUT slot=1", "1 NOTE got v from A",
				"1 OUTPUT trail=x", "1 OUTPUT trail=y", "1 OUTPUT mood=busy",
			})
			expect(t, "semantics", fmt.Sprint(slot.Semantics(), trail.Semantics(), mood.Semantics()), "once sequence current")
		})
	}
}

func TestOutputViolations(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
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
			sim := runScripted(mode, nodeIDs("A"), algo, nil)
			var got []string
			for _, v := range sim.Violations() {
				got = append(got, v.Text)
			}
			expect(t, "violations", got, []string{
				"slot output more than once",
				"slot output more than once (instance j)",
			})
			expect(t, "trace", len(logOf(sim, "A", "VIOLATION")), 2)
		})
	}
}

func TestStopOnRequest(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			ids := nodeIDs("A", "B", "C")
			// Each node ticks every 3; A asks to stop at 6, B at 9; C at 3,
			// but C restarts at 7 (clearing its request) and asks again at 13.
			algo := &scripted{
				start: func(n *core.Node) { n.SetTimer(3) },
				tick: func(n *core.Node) {
					switch {
					case n.ID() == "A" && n.Now() == 6, n.ID() == "B" && n.Now() == 9,
						n.ID() == "C" && (n.Now() == 3 || n.Now() == 13):
						n.RequestStop()
					}
					n.SetTimer(3)
				},
			}
			sim := runScripted(mode, ids, algo, func(c *core.SimConfig) {
				c.StopOnRequest = true
				c.ScheduledCrashes = map[core.NodeID]int64{"C": 5}
				c.ScheduledRecoveries = map[core.NodeID]int64{"C": 7}
			})
			recs := sim.Logger().Records()
			end := recs[len(recs)-1]
			expect(t, "end", fmt.Sprintf("%v %d %s", end.Kind, end.Time, end.Text), "SIM_END 13 every node requested it")
			for _, r := range recs {
				if r.Time > 13 {
					t.Fatalf("event after the stop: %+v", r)
				}
			}
		})
	}
}

func TestStopWhenAndMarks(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			ids := nodeIDs("A", "B")
			algo := &scripted{
				start: func(n *core.Node) { tA.Every(n, 2) },
				tick:  func(n *core.Node) { mood.Emit(n, fmt.Sprint(n.Now())) },
			}
			sim := runScripted(mode, ids, algo, func(c *core.SimConfig) {
				c.StopWhen = func(s *core.Simulator) bool { return len(mood.Values(s, "B")) >= 4 }
				c.Marks = []core.Mark{{Time: 4, Label: "attack"}, {Time: 0, Label: "warm-up"}, {Time: 50, Label: "never"}}
			})
			expect(t, "outputs of B", len(sim.Emissions("B")), 4)
			var marks []string
			for _, r := range sim.Logger().Records() {
				if r.Kind == core.KindMark {
					marks = append(marks, fmt.Sprintf("%d %s", r.Time, r.Name))
				}
			}
			expect(t, "marks", marks, []string{"0 warm-up", "4 attack"})
			recs := sim.Logger().Records()
			// 2 starts, 2 marks, 4 ticks of each node
			expect(t, "end", recs[len(recs)-1].Details(), "steps=12 stopped: StopWhen")
		})
	}
}

// ── Random streams (C2) ──────────────────────────────────────────────────────

// randomWalker: every node draws from n.Rand at start and at each tick, and
// sends its draws around.
type randomWalker struct {
	j     *journal
	extra map[core.NodeID]int // draws to waste at start, per node
}

func (a *randomWalker) OnStart(n *core.Node) {
	for i := 0; i < a.extra[n.ID()]; i++ {
		n.Rand().Int63()
	}
	a.j.add(n, "%d", n.Rand().Intn(1000))
	n.SetTimer(1 + n.Rand().Int63n(5))
}

func (a *randomWalker) OnMessage(*core.Node, core.Message) {}

func (a *randomWalker) OnTick(n *core.Node) {
	v := n.Rand().Intn(1000)
	a.j.add(n, "%d", v)
	n.Broadcast(v)
	if n.Now() < 20 {
		n.SetTimer(1 + n.Rand().Int63n(5))
	}
}

func TestNodeRand(t *testing.T) {
	ids := nodeIDs("A", "B", "C", "D")
	run := func(mode core.ExecutionMode, seed int64, rep int, extra map[core.NodeID]int) (*journal, *core.Simulator) {
		j := &journal{}
		sim := runScripted(mode, ids, &randomWalker{j: j, extra: extra}, func(c *core.SimConfig) {
			c.Seed, c.Replication, c.Delay = seed, rep, &core.SeededDelay{Min: 1, Max: 9}
			c.Failures = &core.FailureConfig{NodeFailureRate: 0.5, FailureDurationMin: 3, FailureDurationMax: 6, FirstFailureAfter: 2}
		})
		return j, sim
	}
	base, baseSim := run(core.ModeSequential, 1, 0, nil)
	par, _ := run(core.ModeParallel, 1, 0, nil)
	for _, id := range ids {
		expect(t, "same draws in both engines "+string(id), par.get(id), base.get(id))
	}
	if fmt.Sprint(base.get("A")) == fmt.Sprint(base.get("B")) {
		t.Errorf("nodes A and B drew the same numbers: %v", base.get("A"))
	}
	other, _ := run(core.ModeSequential, 1, 1, nil)
	if fmt.Sprint(other.get("A")) == fmt.Sprint(base.get("A")) {
		t.Errorf("another replication drew the same numbers")
	}
	// Node A draws more: only A's own draws change; B's draws, the failure
	// schedule and the delays of B's messages do not.
	wasteful, wSim := run(core.ModeSequential, 1, 0, map[core.NodeID]int{"A": 3})
	if fmt.Sprint(wasteful.get("A")) == fmt.Sprint(base.get("A")) {
		t.Errorf("A's extra draws changed nothing")
	}
	expect(t, "B's first draw", wasteful.get("B")[0], base.get("B")[0])
	expect(t, "failure schedule", scheduleOf(wSim), scheduleOf(baseSim))
}

// TestStreamsIsolateComponents: the failure schedule and the Byzantine nodes
// do not depend on the delay model (they used to share one generator).
func TestStreamsIsolateComponents(t *testing.T) {
	ids := nodeIDs("A", "B", "C", "D", "E", "F")
	var want string
	for i, d := range []core.DelayModel{&core.FixedDelay{Min: 1, Max: 5}, &core.PerLinkDelay{Min: 1, Max: 5}, &core.SeededDelay{Min: 1, Max: 5}} {
		sim := runScripted(core.ModeSequential, ids, idleAlgo{}, func(c *core.SimConfig) {
			c.Seed, c.Delay = 4, d
			c.Failures = &core.FailureConfig{NodeFailureRate: 0.5, LinkFailureRate: 0.2, FailureDurationMin: 3, FailureDurationMax: 9, FirstFailureAfter: 2}
			c.Byzantine = &core.ByzantineConfig{ByzantineNodeRate: 0.34, Adversary: adversary.Intercept(adversary.Silent{})}
		})
		got := scheduleOf(sim) + fmt.Sprint(logOf(sim, "", "NODE_BYZANTINE"))
		var byz []core.NodeID
		for _, id := range ids {
			if sim.IsByzantine(id) {
				byz = append(byz, id)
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
			b.WriteString(r.Details() + "; ")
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
// volatile ones do not; both read the same way, in both engines.
func TestStableVars(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			j := &journal{}
			algo := &scripted{start: func(n *core.Node) {
				j.add(n, "durable=%d counter=%d journal=%v", durable.Get(n), counter.Get(n), journalS.Get(n))
				durable.Set(n, durable.Get(n)+1)
				counter.Set(n, counter.Get(n)+1)
				journalS.Set(n, append(journalS.Get(n), fmt.Sprint("start@", n.Now())))
			}}
			sim := runScripted(mode, nodeIDs("A", "B"), algo, func(c *core.SimConfig) {
				c.ScheduledCrashes = map[core.NodeID]int64{"A": 5, "B": 5}
				c.ScheduledRecoveries = map[core.NodeID]int64{"A": 10}
			})
			expect(t, "A", j.get("A"), []string{
				"0:durable=0 counter=0 journal=[]",
				"10:durable=1 counter=0 journal=[start@0]",
			})
			expect(t, "stable read by an oracle", durable.Get(sim.Inspect("A")), 2)
			expect(t, "volatile read by an oracle", counter.Get(sim.Inspect("A")), 1)
			expect(t, "stable is stable", durable.Stable() && !counter.Stable(), true)
		})
	}
}
