package core_test

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/network"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

// Tests of the adversary API (roadmap item C3): puppets, the threat model,
// the budget, knowledge, slow nodes, the instant hook, loss.

// scriptAdv is an adversary whose hooks are given as functions; a nil hook
// behaves like adversary.Base.
type scriptAdv struct {
	adversary.Base
	start   func(ctl core.Control)
	event   func(p *core.Puppet, ev core.Event)
	send    func(ctl core.Control, m core.InFlight) core.Fate
	instant func(ctl core.Control)
}

func (a *scriptAdv) Start(ctl core.Control) {
	if a.start != nil {
		a.start(ctl)
	}
}

func (a *scriptAdv) OnEvent(p *core.Puppet, ev core.Event) {
	if a.event != nil {
		a.event(p, ev)
		return
	}
	a.Base.OnEvent(p, ev)
}

func (a *scriptAdv) OnSend(ctl core.Control, m core.InFlight) core.Fate {
	if a.send != nil {
		return a.send(ctl, m)
	}
	return core.Fate{}
}

func (a *scriptAdv) OnInstant(ctl core.Control) {
	if a.instant != nil {
		a.instant(ctl)
	}
}

// greeter: every node greets every neighbour at start and records what it
// receives.
func greeter(j *journal) *scripted {
	return &scripted{
		start: func(n *core.Node) { n.Broadcast("hi from " + n.Name()) },
		msg:   func(n *core.Node, m core.Message) { j.add(n, "%s:%v", n.NameOf(m.From), m.Payload) },
	}
}

// abcd are the nodes of advRun.
var abcd = core.NewNodes("A", "B", "C", "D")

// Node IDs of abcd, for the adversaries and the algorithms of the tests.
var (
	idA = abcd.ID("A")
	idB = abcd.ID("B")
	idC = abcd.ID("C")
	idD = abcd.ID("D")
)

func advRun(t *testing.T, adv core.Adversary, coalition []core.NodeID, threat core.ThreatModel, budget core.Budget, algo core.Algorithm, tweak func(*core.SimConfig)) *core.Simulator {
	t.Helper()
	cfg := core.SimConfig{
		Nodes: abcd, Topology: topology.FullMesh(abcd), Algorithm: algo,
		Delay: &core.FixedDelay{Min: 2, Max: 2}, LogOutput: io.Discard, MaxTime: 200,
		Threat:    threat,
		Byzantine: &core.ByzantineConfig{FixedByzantineNodes: coalition, Adversary: adv, Budget: budget},
	}
	if tweak != nil {
		tweak(&cfg)
	}
	sim := core.New(cfg)
	sim.Run()
	return sim
}

func recordsOf(sim *core.Simulator, k core.Kind) []string {
	var out []string
	for _, r := range sim.Logger().Records() {
		if r.Kind == k {
			out = append(out, fmt.Sprintf("%d %s", r.Time, r.Details(sim.Nodes())))
		}
	}
	return out
}

func TestPuppets(t *testing.T) {
	j := &journal{}
	var kinds []string
	calls := 0
	adv := &scriptAdv{event: func(p *core.Puppet, ev core.Event) {
		kinds = append(kinds, fmt.Sprintf("%d:%d", p.Now(), ev.Kind))
		h := p.Honest()
		calls++
		if len(p.Honest()) != len(h) {
			t.Errorf("Honest ran twice")
		}
		for _, a := range h {
			if a.IsSend() && a.To() == idC {
				a = a.WithPayload("lie")
			}
			p.Perform(a)
		}
	}}
	sim := advRun(t, adv, abcd.IDs("B"), core.ThreatModel{}, core.Budget{}, greeter(j), func(c *core.SimConfig) {
		c.Failures = core.Schedule{{Node: idB, At: 5, Until: 9}}
	})
	expect(t, "C hears", j.get("C"), []string{"2:A:hi from A", "2:B:lie", "2:D:hi from D", "11:B:lie"})
	expect(t, "A hears", j.get("A")[0], "2:B:hi from B")
	// B's events: start, three greetings, the restart after recovery.
	expect(t, "events of B", kinds, []string{"0:1", "2:2", "2:2", "2:2", "9:1"})
	expect(t, "BYZ_SEND records", len(recordsOf(sim, core.KindByzSend)), 6)
	_ = calls
}

func TestThreatModel(t *testing.T) {
	// The adversary tries, on the message A→C, to drop, tamper with,
	// duplicate it; and injects a forged message from A to D.
	attack := func(fate core.Fate) *scriptAdv {
		return &scriptAdv{
			start: func(ctl core.Control) { ctl.Inject(idA, idD, "forged hello", 1) },
			send: func(ctl core.Control, m core.InFlight) core.Fate {
				if m.From == idA && m.To == idC {
					return fate
				}
				return core.Fate{}
			},
		}
	}
	cases := []struct {
		name   string
		fate   core.Fate
		threat core.ThreatModel
		wantC  []string
		wantD  string // what D hears first
		refuse int
	}{
		{"BFT model refuses everything", core.Fate{Drop: true}, core.ThreatModel{},
			[]string{"2:A:hi from A", "2:B:hi from B", "2:D:hi from D"}, "2:A:hi from A", 2},
		{"drop", core.Fate{Drop: true}, core.ThreatModel{Drop: true},
			[]string{"2:B:hi from B", "2:D:hi from D"}, "2:A:hi from A", 1},
		{"tamper", core.Fate{Replace: "tampered hi"}, core.ThreatModel{Tamper: true},
			[]string{"2:A:tampered hi", "2:B:hi from B", "2:D:hi from D"}, "2:A:hi from A", 1},
		{"duplicate", core.Fate{Copies: 1}, core.ThreatModel{Replay: true},
			[]string{"2:A:hi from A", "2:A:hi from A", "2:B:hi from B", "2:D:hi from D"}, "2:A:hi from A", 1},
		{"delay is always allowed", core.Fate{Delay: 7}, core.ThreatModel{},
			[]string{"2:B:hi from B", "2:D:hi from D", "7:A:hi from A"}, "2:A:hi from A", 1},
		{"forge", core.Fate{}, core.ThreatModel{Forge: true},
			[]string{"2:A:hi from A", "2:B:hi from B", "2:D:hi from D"}, "1:A:forged hello", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			j := &journal{}
			sim := advRun(t, attack(tc.fate), nil, tc.threat, core.Budget{}, greeter(j), nil)
			expect(t, "C hears", j.get("C"), tc.wantC)
			expect(t, "D hears first", j.get("D")[0], tc.wantD)
			expect(t, "refusals", len(recordsOf(sim, core.KindAdvRefused)), tc.refuse)
		})
	}
}

// TestAuthenticityInTrace: forged, tampered and duplicated deliveries are
// marked in the trace, which is what an authenticity oracle reads.
func TestAuthenticityInTrace(t *testing.T) {
	adv := &scriptAdv{
		start: func(ctl core.Control) { ctl.Inject(idA, idD, "forged", 1) },
		send: func(ctl core.Control, m core.InFlight) core.Fate {
			switch {
			case m.From == idA && m.To == idC:
				return core.Fate{Replace: "tampered"}
			case m.From == idB && m.To == idC:
				return core.Fate{Copies: 1}
			}
			return core.Fate{}
		},
	}
	sim := advRun(t, adv, nil, core.ThreatModel{Forge: true, Tamper: true, Replay: true}, core.Budget{}, greeter(&journal{}), nil)
	var marked []string
	for _, r := range sim.Logger().Records() {
		if r.Kind == core.KindMsgDeliver && r.Text != "" {
			marked = append(marked, fmt.Sprintf("%s→%s %s", sim.Name(r.From), sim.Name(r.To), r.Text))
		}
	}
	expect(t, "non-authentic deliveries", marked, []string{"A→D forged", "A→C tampered", "B→C duplicated"})
}

func TestRedeliver(t *testing.T) {
	var seen core.MsgID
	adv := &scriptAdv{
		send: func(ctl core.Control, m core.InFlight) core.Fate {
			if m.From == idA && m.To == idB {
				seen = m.ID
			}
			return core.Fate{}
		},
		instant: func(ctl core.Control) {
			if ctl.Now() == 2 {
				ctl.Redeliver(seen, idB, 3)
				ctl.Redeliver(seen, idC, 3)
			}
		},
	}
	// Delivering again to the receiver is a replay; to another node it is
	// also tampering with the destination.
	cases := []struct {
		threat         core.ThreatModel
		toB, toC       []string
		replays, refus int
	}{
		{core.ThreatModel{}, []string{}, []string{}, 0, 2},
		{core.ThreatModel{Replay: true}, []string{"5:A:hi from A"}, []string{}, 1, 1},
		{core.ThreatModel{Replay: true, Tamper: true}, []string{"5:A:hi from A"}, []string{"5:A:hi from A"}, 2, 0},
	}
	for _, tc := range cases {
		j := &journal{}
		sim := advRun(t, adv, nil, tc.threat, core.Budget{}, greeter(j), nil)
		expect(t, fmt.Sprintf("%+v: B hears again", tc.threat), j.get("B")[3:], tc.toB)
		expect(t, fmt.Sprintf("%+v: C hears again", tc.threat), j.get("C")[3:], tc.toC)
		expect(t, fmt.Sprintf("%+v: replays", tc.threat), len(recordsOf(sim, core.KindAdvReplay)), tc.replays)
		expect(t, fmt.Sprintf("%+v: refusals", tc.threat), len(recordsOf(sim, core.KindAdvRefused)), tc.refus)
	}
}

func TestKnowledge(t *testing.T) {
	var inspected []bool
	var know []any
	adv := &scriptAdv{instant: func(ctl core.Control) {
		if ctl.Now() == 2 {
			inspected = []bool{ctl.Inspect(idA).Exists(), ctl.Inspect(idB).Exists()}
			know = ctl.Knowledge()
		}
	}}
	opaque := &scriptAdv{send: func(ctl core.Control, m core.InFlight) core.Fate {
		if m.From != idB && m.Payload != nil {
			t.Errorf("opaque channel, payload visible: %v", m)
		}
		if m.From == idB && m.Payload == nil {
			t.Errorf("a puppet's payload is hidden from the adversary")
		}
		return core.Fate{}
	}}
	advRun(t, adv, abcd.IDs("B"), core.ThreatModel{Knowledge: core.Observed}, core.Budget{}, greeter(&journal{}), nil)
	expect(t, "inspect A, B", inspected, []bool{false, true})
	if len(know) != 3 { // the greetings of A, C, D (B's own are not learned)
		t.Errorf("knowledge = %v", know)
	}
	advRun(t, adv, abcd.IDs("B"), core.ThreatModel{}, core.Budget{}, greeter(&journal{}), nil)
	expect(t, "full knowledge: inspect A, B", inspected, []bool{true, true})
	advRun(t, opaque, abcd.IDs("B"), core.ThreatModel{Opaque: true}, core.Budget{}, greeter(&journal{}), nil)
}

func TestBudgetAndCorruption(t *testing.T) {
	// A ticker: every node ticks every 2 and reports to A.
	j := &journal{}
	ticker := &scripted{
		start: func(n *core.Node) { tA.Every(n, 2) },
		tick: func(n *core.Node) {
			if n.ID() != idA {
				n.Send(idA, "tick")
			}
		},
		msg: func(n *core.Node, m core.Message) { j.add(n, "%s", n.NameOf(m.From)) },
	}
	silence := func(p *core.Puppet, ev core.Event) { p.Honest() } // puppets say nothing
	adv := &scriptAdv{
		event: silence,
		instant: func(ctl core.Control) {
			switch ctl.Now() {
			case 4:
				ctl.Corrupt(idB)
				ctl.Corrupt(idC) // over the budget of 1
			case 10:
				ctl.Release(idB)
				ctl.Crash(idD)
				ctl.Crash(idC) // over the budget of 1 crash
			}
		},
	}
	sim := advRun(t, adv, nil, core.ThreatModel{}, core.Budget{Corruptions: 1, Crashes: 1, Delay: 3}, ticker, nil)
	// B is corrupted at 4, effective at 7 (Delay): its ticks sent at 2, 4,
	// 6 reach A at 4, 6, 8, then stop; released at 10, it restarts and
	// ticks again from 12 (reaching A at 14). D crashes at the end of
	// instant 10, after its tick of 10 (reaching A at 12).
	var fromB, fromD []string
	for _, e := range j.get("A") {
		switch {
		case strings.HasSuffix(e, ":B"):
			fromB = append(fromB, e)
		case strings.HasSuffix(e, ":D"):
			fromD = append(fromD, e)
		}
	}
	expect(t, "ticks of B at A", fromB[:4], []string{"4:B", "6:B", "8:B", "14:B"})
	expect(t, "last tick of D", fromD[len(fromD)-1], "12:D")
	expect(t, "refusals", recordsOf(sim, core.KindAdvRefused), []string{
		"4 corrupt C: budget of 1 corruptions exhausted",
		"10 crash C: budget of 1 crashes exhausted",
	})
	expect(t, "corruptions", recordsOf(sim, core.KindNodeByzantine), []string{"7 node marked as Byzantine"})
	expect(t, "releases", len(recordsOf(sim, core.KindNodeRelease)), 1)
	expect(t, "B up at the end", sim.IsUp(idB), true)
	expect(t, "B correct (it was Byzantine for a while)", sim.IsCorrect(idB), false)
}

func TestSimultaneousAndLinks(t *testing.T) {
	adv := &scriptAdv{
		start: func(ctl core.Control) {
			ctl.Corrupt(idC) // initial coalition B + C = 2 = Simultaneous
			ctl.Corrupt(idD)
		},
		send: func(ctl core.Control, m core.InFlight) core.Fate {
			if m.From == idA {
				return core.Fate{Delay: 9} // budget: one link
			}
			return core.Fate{}
		},
	}
	sim := advRun(t, adv, abcd.IDs("B"), core.ThreatModel{}, core.Budget{Corruptions: 5, Simultaneous: 2, Links: 1}, greeter(&journal{}), nil)
	refused := recordsOf(sim, core.KindAdvRefused)
	expect(t, "refusals", len(refused), 3) // D, and two of A's three links
	expect(t, "first refusal", refused[0], "0 corrupt D: at most 2 nodes corrupted at once")
}

func TestSlowNode(t *testing.T) {
	j := &journal{}
	adv := &scriptAdv{start: func(ctl core.Control) { ctl.Slow(idA, 3, 100) }}
	advRun(t, adv, nil, core.ThreatModel{}, core.Budget{}, greeter(j), nil)
	expect(t, "B hears A", j.get("B")[2], "6:A:hi from A") // delay 2 x 3
}

// TestOnInstant: OnInstant is called after every instant with events, the
// last one too, whether the run ends by itself or at the horizon.
func TestOnInstant(t *testing.T) {
	for maxTime, want := range map[int64][]int64{0: {0, 5, 7}, 5: {0, 5}} {
		var instants []int64
		adv := &scriptAdv{instant: func(ctl core.Control) { instants = append(instants, ctl.Now()) }}
		advRun(t, adv, nil, core.ThreatModel{}, core.Budget{}, &scripted{
			start: func(n *core.Node) {
				if n.ID() == idA {
					n.SetTimer(5)
				}
			},
			tick: func(n *core.Node) { n.Broadcast("x") },
		}, func(c *core.SimConfig) { c.MaxTime = maxTime })
		expect(t, fmt.Sprintf("instants with MaxTime %d", maxTime), instants, want)
	}
}

func TestLoss(t *testing.T) {
	count := func(p float64) (int, string) {
		j := &journal{}
		nodes := core.NewNodes("A", "B", "C", "D", "E", "F")
		sim := core.New(core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: greeter(j),
			Delay: &core.SeededDelay{Min: 1, Max: 4}, Seed: 8, LogOutput: io.Discard,
			Loss: network.Bernoulli{P: p}})
		sim.Run()
		n := 0
		var all []string
		for _, name := range nodes.Names() {
			n += len(j.get(name))
			all = append(all, j.get(name)...)
		}
		return n, strings.Join(all, ",") + fmt.Sprint(len(recordsOf(sim, core.KindMsgDrop)))
	}
	if n, _ := count(0); n != 30 {
		t.Errorf("P=0: %d deliveries, want 30", n)
	}
	if n, _ := count(1); n != 0 {
		t.Errorf("P=1: %d deliveries, want 0", n)
	}
	n, first := count(0.3)
	_, again := count(0.3)
	if n == 0 || n == 30 || first != again {
		t.Errorf("P=0.3: %d deliveries; the same losses when run again: %v", n, first == again)
	}
}

// TestThreatModelRefusals: on a correct node's message, without
// ThreatModel.Tamper the adversary can neither replace the payload nor
// redirect it, and without ThreatModel.Replay it cannot duplicate it; the
// refusal is recorded and the message goes through unchanged.
func TestThreatModelRefusals(t *testing.T) {
	for _, fate := range []core.Fate{{Replace: "tampered"}, {Redirect: true, To: idD}, {Copies: 1}} {
		adv := &scriptAdv{send: func(ctl core.Control, m core.InFlight) core.Fate {
			if m.From == idA && m.To == idC {
				return fate
			}
			return core.Fate{}
		}}
		j := &journal{}
		sim := advRun(t, adv, nil, core.ThreatModel{Drop: true, Forge: true}, core.Budget{}, greeter(j), nil)
		expect(t, fmt.Sprintf("%+v: C hears", fate), j.get("C"), []string{"2:A:hi from A", "2:B:hi from B", "2:D:hi from D"})
		expect(t, fmt.Sprintf("%+v: D hears", fate), j.get("D"), []string{"2:A:hi from A", "2:B:hi from B", "2:C:hi from C"})
		expect(t, fmt.Sprintf("%+v: refusals", fate), len(recordsOf(sim, core.KindAdvRefused)), 1)
	}
}

// TestPuppetActions: a puppet acts as a node does — Send, Broadcast,
// Multicast, SetTimer — and Honest shows every kind of action the
// algorithm records, outputs included.
func TestPuppetActions(t *testing.T) {
	var kinds []core.ActionType
	ticked := false
	adv := &scriptAdv{event: func(p *core.Puppet, ev core.Event) {
		switch ev.Kind {
		case core.EventStart:
			for _, a := range p.Honest() {
				kinds = append(kinds, a.Type())
			}
			p.Multicast("m from "+p.Name(), idB, idC)
			p.SetTimer(3)
		case core.EventTick:
			ticked = true
		}
	}}
	j := &journal{}
	algo := &scripted{
		start: func(n *core.Node) {
			outputs.Deliver.Emit(n, "x")
			n.Note("hello")
			n.Send(idB, "honest")
		},
		msg: func(n *core.Node, m core.Message) { j.add(n, "%s:%v", n.NameOf(m.From), m.Payload) },
	}
	advRun(t, adv, []core.NodeID{idA}, core.ThreatModel{}, core.Budget{}, algo, nil)
	expect(t, "honest actions", kinds, []core.ActionType{core.ActionOutput, core.ActionNote, core.ActionSend})
	expect(t, "B hears", j.get("B"), []string{"2:A:m from A", "2:C:honest", "2:D:honest"}) // the puppet A sends no honest message
	expect(t, "C hears", j.get("C"), []string{"2:A:m from A"})
	expect(t, "puppet's timer fired", ticked, true)
}

// TestReleaseOfACrashedNode: the adversary cannot release a crashed puppet
// (it would bring it back to life): the release is refused, and recorded.
func TestReleaseOfACrashedNode(t *testing.T) {
	var err error
	adv := &scriptAdv{instant: func(ctl core.Control) {
		if ctl.Now() == 2 {
			err = ctl.Release(idA)
		}
	}}
	sim := advRun(t, adv, []core.NodeID{idA}, core.ThreatModel{}, core.Budget{}, greeter(&journal{}), func(c *core.SimConfig) {
		c.Failures = core.Schedule{{Node: idA, At: 1}}
	})
	if err == nil {
		t.Error("the release of a crashed node was accepted")
	}
	expect(t, "refusals", recordsOf(sim, core.KindAdvRefused), []string{"2 release A: node crashed"})
	expect(t, "A crashed at the end", sim.IsCrashed(idA), true)
}
