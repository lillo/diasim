package metrics_test

import (
	"io"
	"testing"

	"github.com/lillo/diasim/examples/broadcast/bracha"
	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/examples/consensus/raft"
	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/metrics"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

func run(cfg core.SimConfig) *core.Simulator {
	cfg.LogOutput = io.Discard
	sim := core.New(cfg)
	sim.Run()
	return sim
}

// Flooding on a line A-B-C-D with delay 2: deliveries at 0, 2, 4, 6.
func TestBroadcastMeasures(t *testing.T) {
	nodes := core.Numbered("N", 4)
	ids := nodes.All()
	line := topology.New()
	for _, id := range ids {
		line.AddNode(id)
	}
	for i := 0; i+1 < len(ids); i++ {
		line.AddBiEdge(ids[i], ids[i+1])
	}
	sim := run(core.SimConfig{Nodes: nodes, Topology: line, Delay: &core.FixedDelay{Min: 2, Max: 2},
		Algorithm: &naiveflood.Algorithm{Initiator: nodes.ID("N0"), Value: "v"}})
	if r := metrics.ValidityRate(sim, ids, "v"); r != 1 {
		t.Errorf("validity rate %v", r)
	}
	for q, want := range map[float64]float64{0.25: 0, 0.5: 2, 0.75: 4, 1: 6} {
		if got, ok := metrics.DeliveryLatency(sim, ids, q); !ok || got != want {
			t.Errorf("latency %.2f = %v %v, want %v", q, got, ok, want)
		}
	}
	if _, v := metrics.BroadcastViolation(sim, ids, nodes.ID("N0"), "v"); v || !metrics.Totality(sim, ids) {
		t.Errorf("violation %v, totality %v", v, metrics.Totality(sim, ids))
	}
	// N2 crashes at 3: N3 never gets the value.
	sim = run(core.SimConfig{Nodes: nodes, Topology: line, Delay: &core.FixedDelay{Min: 2, Max: 2},
		Algorithm: &naiveflood.Algorithm{Initiator: nodes.ID("N0"), Value: "v"}, Failures: core.Schedule{{Node: nodes.ID("N2"), At: 3}}})
	if got := metrics.ValidityRate(sim, ids, "v"); got != 2.0/3 {
		t.Errorf("validity rate with a crash %v, want 2/3", got)
	}
	if _, ok := metrics.DeliveryLatency(sim, ids, 1); ok || metrics.Totality(sim, ids) {
		t.Errorf("a correct node never delivered: latency and totality must fail")
	}
}

// SplitBrain on Bracha with a coalition of 3 out of 7 (configured for f=2):
// agreement breaks, and BroadcastViolation says when.
func TestFirstViolation(t *testing.T) {
	nodes := core.Numbered("N", 7)
	ids := nodes.All()
	lie := func(p any, g int) any {
		if m, ok := p.(bracha.Msg); ok {
			m.Value = []string{"x", "y"}[g]
			return m
		}
		return p
	}
	for seed := int64(1); seed < 20; seed++ {
		sim := run(core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Seed: seed,
			Delay:     &core.SeededDelay{Min: 1, Max: 5},
			Algorithm: &bracha.Algorithm{Broadcaster: nodes.ID("N0"), Value: "v", F: 2},
			Byzantine: &core.ByzantineConfig{FixedByzantineNodes: nodes.IDs("N0", "N5", "N6"),
				Adversary: &adversary.SplitBrain{Lie: lie}}})
		d := metrics.Deliveries(sim, ids)
		values := map[any]bool{}
		for _, v := range d {
			values[v] = true
		}
		tv, violated := metrics.BroadcastViolation(sim, ids, nodes.ID("N0"), "v")
		if violated != (len(values) > 1) {
			t.Fatalf("seed %d: violated %v, delivered %v", seed, violated, core.ByName(sim, d))
		}
		if !violated {
			continue
		}
		// the violation is the first delivery of the second value by a
		// correct node (Byzantine puppets emit outputs too, and do not count)
		first := map[any]int64{}
		for _, id := range metrics.Correct(sim, ids) {
			for _, e := range sim.Emissions(id) {
				if e.Name == "deliver" {
					if t0, ok := first[e.Value]; !ok || e.Time < t0 {
						first[e.Value] = e.Time
					}
				}
			}
		}
		later := first["x"]
		if first["y"] > later {
			later = first["y"]
		}
		if tv != float64(later) {
			t.Errorf("seed %d: violation at %v, second value first delivered at %d", seed, tv, later)
		}
		return
	}
	t.Fatal("no seed broke agreement")
}

// forked commits a different value at position 0 on N1: a log violation.
type forked struct{}

func (forked) OnStart(n *core.Node) {
	v := "a"
	if n.Name() == "N1" {
		n.SetTimer(5)
		return
	}
	outputs.Commit.Emit(n, v)
}
func (forked) OnMessage(*core.Node, core.Message) {}
func (forked) OnTick(n *core.Node)                { outputs.Commit.Emit(n, "b") }

func TestReplicationMeasures(t *testing.T) {
	nodes := core.Numbered("N", 3)
	ids := nodes.All()
	sim := run(core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: forked{}})
	if tv, ok := metrics.LogViolation(sim, ids); !ok || tv != 5 {
		t.Errorf("log violation %v %v, want at 5", tv, ok)
	}
	values := []any{"a", "b", "c"}
	nodes = core.Numbered("N", 5)
	ids = nodes.All()
	sim = run(core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Seed: 2, MaxTime: 2000,
		Delay: &core.SeededDelay{Min: 1, Max: 4}, Algorithm: &raft.Algorithm{Initiator: nodes.ID("N4"), Values: values}})
	if r := metrics.ValuesCorrectRate(sim, ids, values, true); r != 1 {
		t.Errorf("values correct %v", r)
	}
	if _, v := metrics.LogViolation(sim, ids); v {
		t.Errorf("raft: log violation")
	}
	te, ok := metrics.ElectionTime(sim, ids)
	tc, ok2 := metrics.AllCommitted(sim, ids, values)
	if !ok || !ok2 || te <= 0 || tc <= te {
		t.Errorf("election at %v (%v), all committed at %v (%v)", te, ok, tc, ok2)
	}
	if a := metrics.LeaderAgreementRate(sim, ids); a != 1 {
		t.Errorf("leader agreement %v", a)
	}
}

// emitter delivers a fixed value on every node: N0 its own, the others Value.
type emitter struct{ Own, Value any }

func (e emitter) OnStart(n *core.Node) {
	if n.Name() == "N0" {
		outputs.Deliver.Emit(n, e.Own)
		return
	}
	outputs.Deliver.Emit(n, e.Value)
}
func (emitter) OnMessage(*core.Node, core.Message) {}
func (emitter) OnTick(*core.Node)                  {}

// Values are compared by type and content: "1" is not 1, and values that
// == cannot compare (slices) are compared by content, without a panic.
func TestValuesByTypeAndContent(t *testing.T) {
	nodes := core.Numbered("N", 3)
	ids := nodes.All()
	cfg := func(own, v any) core.SimConfig {
		return core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: emitter{Own: own, Value: v}}
	}
	sim := run(cfg("1", 1))
	if metrics.Agreement(sim, ids) {
		t.Errorf(`"1" and 1 agree`)
	}
	if r := metrics.ValidityRate(sim, ids, "1"); r != 1.0/3 {
		t.Errorf(`validity rate of "1" = %v, want 1/3`, r)
	}
	sim = run(cfg([]int{1, 2}, []int{1, 2}))
	if !metrics.Agreement(sim, ids) || metrics.ValidityRate(sim, ids, []int{1, 2}) != 1 {
		t.Errorf("equal slices: agreement %v, validity rate %v", metrics.Agreement(sim, ids), metrics.ValidityRate(sim, ids, []int{1, 2}))
	}
	if _, violated := metrics.BroadcastViolation(sim, ids, nodes.ID("N0"), []int{1, 2}); violated {
		t.Errorf("equal slices: a violation")
	}
}

// scriptedBroadcast delivers what deliveries says (by node name, the value
// delivered at t=1, 2, ...; nil: nothing at that time), and may break the
// semantics of another output: what BroadcastViolation must judge on the
// deliver output alone.
type scriptedBroadcast struct {
	deliveries  map[string][]any
	decideTwice bool
}

var tick = core.NewTimer("tick")

func (a scriptedBroadcast) OnStart(n *core.Node) {
	if a.decideTwice {
		outputs.Decide.Emit(n, 1)
		outputs.Decide.Emit(n, 2)
	}
	tick.Every(n, 1)
}

func (scriptedBroadcast) OnMessage(*core.Node, core.Message) {}

func (a scriptedBroadcast) OnTick(n *core.Node) {
	if vs := a.deliveries[n.Name()]; int(n.Now()) <= len(vs) && vs[n.Now()-1] != nil {
		outputs.Deliver.Emit(n, vs[n.Now()-1])
	}
}

// TestBroadcastViolationContract: broadcast safety is judged on the deliver
// output of the correct nodes alone — agreement, validity, integrity (no
// node delivers twice) — and the time is that of the first breach.
func TestBroadcastViolationContract(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C")
	cases := []struct {
		name string
		algo scriptedBroadcast
		want float64 // -1: no violation
	}{
		{"safe", scriptedBroadcast{deliveries: map[string][]any{"A": {"v"}, "B": {"v"}, "C": {"v"}}}, -1},
		{"other outputs break their semantics", scriptedBroadcast{deliveries: map[string][]any{"A": {"v"}, "B": {"v"}}, decideTwice: true}, -1},
		{"disagreement", scriptedBroadcast{deliveries: map[string][]any{"A": {"v"}, "B": {nil, "v"}, "C": {nil, nil, "w"}}}, 3},
		{"validity", scriptedBroadcast{deliveries: map[string][]any{"A": {nil, "w"}}}, 2},
		{"integrity: twice the same value", scriptedBroadcast{deliveries: map[string][]any{"A": {"v", "v"}}}, 2},
	}
	for _, tc := range cases {
		sim := run(core.SimConfig{Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: tc.algo, MaxTime: 5})
		got, violated := metrics.BroadcastViolation(sim, nodes.All(), nodes.ID("A"), "v")
		if !violated {
			got = -1
		}
		if got != tc.want {
			t.Errorf("%s: violation at %v, want %v", tc.name, got, tc.want)
		}
	}
}
