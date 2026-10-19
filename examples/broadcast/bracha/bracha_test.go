package bracha_test

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/lillo/diasim/examples/broadcast/bracha"
	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

// config is Bracha on n processes N0 ... N(n-1), with the named broadcaster.
func config(n, f int, broadcaster string, value any) core.SimConfig {
	nodes := core.Numbered("N", n)
	ids := nodes.All()
	return core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
		Algorithm: &bracha.Algorithm{Cluster: ids, Broadcaster: nodes.ID(broadcaster), Value: value, F: f},
		Delay:     &core.SeededDelay{Min: 1, Max: 8}, LogOutput: io.Discard, MaxTime: 1000,
	}
}

func run(cfg core.SimConfig) *core.Simulator {
	sim := core.New(cfg)
	sim.Run()
	return sim
}

// nodes4 are the nodes of the runs on 4 processes (config(4, ...)), for the
// adversaries that name them.
var nodes4 = core.Numbered("N", 4)

// checkProperties checks consistency, validity (with a correct
// broadcaster), integrity and totality on the correct processes.
func checkProperties(t *testing.T, sim *core.Simulator, ids []core.NodeID, broadcaster core.NodeID, value any) {
	t.Helper()
	got := map[core.NodeID]any{}
	for _, id := range ids {
		if !sim.IsCorrect(id) || sim.RestartCount(id) > 0 {
			continue
		}
		vs := outputs.Deliver.Values(sim, id)
		if len(vs) > 1 {
			t.Fatalf("%s delivered %d times: %v", sim.Name(id), len(vs), vs)
		}
		if len(vs) == 1 {
			got[id] = vs[0]
		}
	}
	var first any
	for id, v := range got {
		if first == nil {
			first = v
		} else if v != first {
			t.Fatalf("consistency: %v and %v delivered (%s)", first, v, sim.Name(id))
		}
		if sim.IsCorrect(broadcaster) && v != value {
			t.Fatalf("validity: %s delivered %v (%T), the broadcaster sent %v (%T)", sim.Name(id), v, v, value, value)
		}
	}
	if len(got) > 0 {
		for _, id := range ids {
			if _, ok := got[id]; !ok && sim.IsCorrect(id) && sim.RestartCount(id) == 0 {
				t.Fatalf("totality: %s did not deliver, others did", sim.Name(id))
			}
		}
	}
	for _, v := range sim.Violations() {
		t.Fatalf("violation: %+v", v)
	}
}

// liar makes its puppets broadcast fixed messages at start, on top of
// behaving correctly.
type liar struct {
	adversary.Base
	msgs []bracha.Msg
}

func (l *liar) OnEvent(p *core.Puppet, ev core.Event) {
	if ev.Kind == core.EventStart {
		for _, m := range l.msgs {
			p.Broadcast(m)
		}
	}
	p.Perform(p.Honest()...)
}

// The int 1 and the string "1" print alike: a Byzantine process must not
// get its "1" delivered in place of the broadcaster's 1 (it did when values
// were compared as text).
func TestValuesComparedByEquality(t *testing.T) {
	for seed := int64(1); seed <= 200; seed++ {
		cfg := config(4, 1, "N0", 1)
		cfg.Seed = seed
		cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: cfg.Nodes.IDs("N3"),
			Adversary: &liar{msgs: []bracha.Msg{{Kind: bracha.Echo, Value: "1"}, {Kind: bracha.Ready, Value: "1"}}}}
		sim := run(cfg)
		checkProperties(t, sim, cfg.Nodes.All(), cfg.Nodes.ID("N0"), 1)
	}
}

// A process that echoed and readied x, crashed and recovered, must not echo
// or ready y for a Byzantine broadcaster that now sends y (it did, breaking
// consistency, when nothing was on stable storage).
type twoFaced struct{ adversary.Base }

func (twoFaced) OnEvent(p *core.Puppet, ev core.Event) {
	if ev.Kind == core.EventStart {
		p.Send(nodes4.ID("N1"), bracha.Msg{Kind: bracha.Send, Value: "x"})
		p.Send(nodes4.ID("N3"), bracha.Msg{Kind: bracha.Send, Value: "x"})
		p.Broadcast(bracha.Msg{Kind: bracha.Echo, Value: "x"})
	}
	p.Honest()
}

func (twoFaced) OnInstant(ctl core.Control) {
	if ctl.Now() == 6 {
		n0 := nodes4.ID("N0")
		ctl.Inject(n0, nodes4.ID("N2"), bracha.Msg{Kind: bracha.Send, Value: "y"}, 1)
		ctl.Inject(n0, nodes4.ID("N3"), bracha.Msg{Kind: bracha.Send, Value: "y"}, 1)
		for _, to := range nodes4.IDs("N1", "N2", "N3") {
			ctl.Inject(n0, to, bracha.Msg{Kind: bracha.Echo, Value: "y"}, 1)
		}
	}
}

func TestRecoveryCannotEquivocate(t *testing.T) {
	for seed := int64(1); seed <= 50; seed++ {
		cfg := config(4, 1, "N0", "x")
		cfg.Seed = seed
		cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
		cfg.Failures = core.Schedule{{Node: cfg.Nodes.ID("N3"), At: 4, Until: 5}}
		cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: cfg.Nodes.IDs("N0"), Adversary: twoFaced{}}
		sim := run(cfg)
		got := map[any]bool{}
		for _, id := range cfg.Nodes.IDs("N1", "N2", "N3") {
			if v, ok := bracha.DeliveredValue(sim, id); ok {
				got[v] = true
			}
		}
		if len(got) > 1 {
			t.Fatalf("seed %d: correct processes delivered %v", seed, got)
		}
	}
}

// A process that delivered, crashed and recovered does not deliver again.
func TestNoDeliveryAfterRestart(t *testing.T) {
	for seed := int64(1); seed <= 30; seed++ {
		cfg := config(10, 1, "N0", "v")
		cfg.Seed = seed
		cfg.Failures = core.Schedule{{Node: cfg.Nodes.ID("N5"), At: 25, Until: 26}}
		sim := run(cfg)
		if vs := outputs.Deliver.Values(sim, cfg.Nodes.ID("N5")); len(vs) > 1 || len(sim.Violations()) > 0 {
			t.Fatalf("seed %d: N5 delivered %v, violations %v", seed, vs, sim.Violations())
		}
	}
}

func TestResilienceBoundChecked(t *testing.T) {
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "n > 3F") {
			t.Errorf("n = 6, F = 2: %v", r)
		}
	}()
	run(config(6, 2, "N0", "v"))
}

func TestIncomparableValuesIgnored(t *testing.T) {
	cfg := config(4, 1, "N0", "v")
	cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: cfg.Nodes.IDs("N3"),
		Adversary: &liar{msgs: []bracha.Msg{{Kind: bracha.Echo, Value: []int{1}}, {Kind: bracha.Ready, Value: []int{1}}}}}
	sim := run(cfg) // no panic
	checkProperties(t, sim, cfg.Nodes.All(), cfg.Nodes.ID("N0"), "v")
}

// The properties under coordinated coalitions of at most F processes, with
// and without a Byzantine broadcaster, on several (n, F).
func TestPropertiesWithinResilience(t *testing.T) {
	lie := func(p any, g int) any {
		if m, ok := p.(bracha.Msg); ok {
			m.Value = []string{"x", "y"}[g]
			return m
		}
		return p
	}
	for _, nf := range [][2]int{{4, 1}, {7, 2}, {8, 2}, {10, 3}, {13, 4}} {
		n, f := nf[0], nf[1]
		nodes := core.Numbered("N", n)
		ids := nodes.All()
		for _, byzBroadcaster := range []bool{false, true} {
			coalition := ids[n-f:]
			if byzBroadcaster {
				coalition = append(nodes.IDs("N0"), ids[n-f+1:]...)
			}
			for seed := int64(1); seed <= 40; seed++ {
				cfg := config(n, f, "N0", "v")
				cfg.Seed = seed
				cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: coalition, Adversary: &adversary.SplitBrain{Lie: lie}}
				sim := run(cfg)
				checkProperties(t, sim, ids, nodes.ID("N0"), "v")
				if !byzBroadcaster && !bracha.AllCorrectDelivered(sim, ids, "v") {
					t.Fatalf("n=%d f=%d seed %d: validity, not every correct process delivered", n, f, seed)
				}
			}
		}
	}
}
