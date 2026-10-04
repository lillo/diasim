package core_test

import (
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"

	"diasim/pkg/core"
	"diasim/pkg/topology"
)

// Tests of the API for algorithm writers (roadmap item C0): Now, typed state
// keys, Broadcast and Multicast, declared timers, and the simulator's view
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
	counter = core.NewKey[int]("counter")
	label   = core.NewKey[string]("label")
	seen    = core.NewKeyWith("seen", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
	history = core.NewKeyWith("history", func() []string { return nil })
)

func TestKeys(t *testing.T) {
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

func TestKeyTypeMismatchPanics(t *testing.T) {
	ids := nodeIDs("A")
	var msg any
	algo := &scripted{start: func(n *core.Node) {
		defer func() { msg = recover() }()
		core.NewKey[string]("counter").Set(n, "not an int")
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
					Adversary: core.SilentAdversary{}}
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

func TestOutputs(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			ids := nodeIDs("A", "B", "C")
			algo := &scripted{
				start: func(n *core.Node) {
					n.SetLeader("C")
					if n.ID() == "A" {
						n.Broadcast("v")
						n.Deliver("v")
						n.OutputFor("slot1", core.Decide, 7)
						n.OutputFor("slot2", core.Decide, 8)
					}
				},
				msg: func(n *core.Node, m core.Message) {
					n.Deliver(m.Payload)
					n.Note("got %v from %s", m.Payload, m.From)
					n.Output(core.Commit, "x")
					n.Output(core.Commit, "y")
					n.SetLeader("B")
				},
			}
			sim := runScripted(mode, ids, algo, nil)
			expect(t, "deliveries", core.OutputsOf[any](sim, core.Deliver), map[core.NodeID]any{"A": "v", "B": "v", "C": "v"})
			expect(t, "leaders", core.OutputsOf[core.NodeID](sim, core.Leader), map[core.NodeID]core.NodeID{"A": "C", "B": "B", "C": "B"})
			var b []string
			for _, o := range sim.Outputs("B") {
				b = append(b, fmt.Sprintf("%d %s %s %v", o.Time, o.Kind, o.Instance, o.Value))
			}
			expect(t, "outputs of B", b, []string{"0 leader  C", "1 deliver  v", "1 commit  x", "1 commit  y", "1 leader  B"})
			var a []string
			for _, o := range sim.Outputs("A") {
				if o.Kind == core.Decide {
					a = append(a, fmt.Sprintf("%s=%v", o.Instance, o.Value))
				}
			}
			expect(t, "decisions of A", a, []string{"slot1=7", "slot2=8"})
			expect(t, "violations", len(sim.Violations()), 0)
			expect(t, "trace of B", logOf(sim, "B", "OUTPUT", "NOTE"), []string{
				"0 OUTPUT leader=C", "1 OUTPUT deliver=v", "1 NOTE got v from A",
				"1 OUTPUT commit=x", "1 OUTPUT commit=y", "1 OUTPUT leader=B",
			})
		})
	}
}

func TestOutputViolations(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			algo := &scripted{start: func(n *core.Node) {
				n.Deliver(1)
				n.Deliver(2)                     // integrity: twice
				n.OutputFor("i", core.Decide, 1) // other instances are independent
				n.OutputFor("j", core.Decide, 1)
				n.OutputFor("j", core.Decide, 2) // twice for instance j
				n.ExitCS()                       // outside
				n.EnterCS()
				n.EnterCS() // already inside
				n.ExitCS()
			}}
			sim := runScripted(mode, nodeIDs("A"), algo, nil)
			var got []string
			for _, v := range sim.Violations() {
				got = append(got, v.Text)
			}
			expect(t, "violations", got, []string{
				"deliver output more than once",
				"decide output more than once (instance j)",
				"exit_cs outside the critical section",
				"enter_cs while already in the critical section",
			})
			expect(t, "trace", len(logOf(sim, "A", "VIOLATION")), 4)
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
				tick:  func(n *core.Node) { n.Output(core.Estimate, n.Now()) },
			}
			sim := runScripted(mode, ids, algo, func(c *core.SimConfig) {
				c.StopWhen = func(s *core.Simulator) bool { return len(s.Outputs("B")) >= 4 }
				c.Marks = []core.Mark{{Time: 4, Label: "attack"}, {Time: 0, Label: "warm-up"}, {Time: 50, Label: "never"}}
			})
			expect(t, "outputs of B", len(sim.Outputs("B")), 4)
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
