package core_test

import (
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/lillo/diasim/examples/broadcast/ackflood"
	"github.com/lillo/diasim/examples/broadcast/bracha"
	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/examples/consensus/raft"
	"github.com/lillo/diasim/examples/election/bully"
	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/network"
	"github.com/lillo/diasim/pkg/topology"
)

// Properties of the engine checked on many configurations: every example,
// on several topologies, with and without failures and losses, with
// several seeds. Each property is something the simulator promises for any
// run, not for a particular scenario.

// knownBug skips a test of a known bug (the item of the review of
// 2026-10-21), unless DIASIM_KNOWN_BUGS is set: the test states the correct
// behaviour, and is enabled when the bug is fixed.
func knownBug(t *testing.T, item, what string) {
	t.Helper()
	if os.Getenv("DIASIM_KNOWN_BUGS") == "" {
		t.Skipf("known bug %s: %s", item, what)
	}
}

// scenario is one configuration of the property tests. build returns a new
// configuration every time: models with state must not be shared by runs.
type scenario struct {
	name  string
	build func() core.SimConfig
}

// probe is an algorithm that exposes its state in the trace: on every event
// it counts the event in stable storage, draws from its random stream, and
// emits both; it gossips to a random neighbour and keeps a timer going.
// Any handler that runs when it should not leaves a visible trace.
type probe struct{}

var (
	probeCount = core.NewStableVar[int]("probe_count")
	probeTimer = core.NewTimer("probe")
	probeOut   = core.NewOutput[string]("probe", core.Current)
)

func (probe) step(n *core.Node) {
	c := probeCount.Get(n) + 1
	probeCount.Set(n, c)
	r := n.Rand().IntN(1000)
	probeOut.Emit(n, fmt.Sprintf("%d/%d", c, r))
	if d := n.Degree(); d > 0 && r%3 == 0 {
		i := 0
		for nb := range n.Neighbors() {
			if i == r%d {
				n.Send(nb, c)
			}
			i++
		}
	}
}

func (p probe) OnStart(n *core.Node)                   { p.step(n); probeTimer.Every(n, 3) }
func (p probe) OnMessage(n *core.Node, _ core.Message) { p.step(n) }
func (p probe) OnTick(n *core.Node)                    { p.step(n) }

// randomAdversary uses every power of the adversary at random, within the
// threat model and the budget: fates of messages in flight, injections and
// replays, corruptions, releases, crashes and slowdowns, puppets that drop
// part of what the honest algorithm would send. It exercises the
// adversary's runtime, not an attack.
type randomAdversary struct {
	adversary.Base
	seen []core.MsgID
}

func pick(r *core.Rand, ids []core.NodeID) core.NodeID {
	if len(ids) == 0 {
		return core.NoNode
	}
	return ids[r.IntN(len(ids))]
}

func (a *randomAdversary) OnSend(ctl core.Control, m core.InFlight) core.Fate {
	a.seen = append(a.seen, m.ID)
	r := ctl.Rand()
	switch r.IntN(16) {
	case 0:
		return core.Fate{Drop: true}
	case 1:
		return core.Fate{Delay: 1 + r.Int64N(8)}
	case 2:
		return core.Fate{Copies: 1}
	case 3:
		return core.Fate{Redirect: true, To: pick(r, ctl.Nodes())}
	case 4:
		return core.Fate{Replace: "garbage"}
	case 5:
		ctl.Inject(m.From, m.To, "forged", 1+r.Int64N(4))
	case 6:
		ctl.Redeliver(a.seen[r.IntN(len(a.seen))], m.To, 1+r.Int64N(4))
	}
	return core.Fate{}
}

func (a *randomAdversary) OnInstant(ctl core.Control) {
	r := ctl.Rand()
	switch r.IntN(24) {
	case 0:
		ctl.Corrupt(pick(r, ctl.Correct()))
	case 1:
		ctl.Release(pick(r, ctl.Puppets()))
	case 2:
		ctl.Crash(pick(r, ctl.Nodes()))
	case 3:
		ctl.Slow(pick(r, ctl.Nodes()), 2, ctl.Now()+10)
	}
}

func (a *randomAdversary) OnEvent(p *core.Puppet, _ core.Event) {
	for _, act := range p.Honest() {
		if !act.IsSend() || p.Rand().IntN(3) > 0 {
			p.Perform(act)
		}
	}
}

// The kinds of scenarios: without failures, with failures and losses, with
// an adversary.
const (
	plain = iota
	withFailures
	withAdversary
)

// propertyScenarios spans the examples, topologies, failures and seeds.
func propertyScenarios(kind int) []scenario {
	nodes := core.Numbered("N", 7)
	ids := nodes.All()
	algos := []struct {
		name string
		mesh bool // the algorithm needs a full mesh
		new  func() core.Algorithm
	}{
		{"probe", false, func() core.Algorithm { return probe{} }},
		{"naiveflood", false, func() core.Algorithm { return &naiveflood.Algorithm{Initiator: ids[0], Value: "x"} }},
		{"ackflood", false, func() core.Algorithm { return &ackflood.Algorithm{Initiator: ids[0], Value: "x"} }},
		{"bracha", true, func() core.Algorithm {
			return &bracha.Algorithm{Cluster: ids, Broadcaster: ids[0], Value: "x", F: 2}
		}},
		{"bully", true, func() core.Algorithm { return &bully.Algorithm{Cluster: ids, MaxDelay: 4} }},
		{"raft", true, func() core.Algorithm {
			return &raft.Algorithm{Cluster: ids, Initiator: ids[0], Values: []any{"a", "b"}, ElectionTimeout: 40}
		}},
	}
	topos := map[string]func() core.TopologyReader{
		"ring":   func() core.TopologyReader { return topology.Ring(nodes) },
		"random": func() core.TopologyReader { return topology.Random(nodes, topology.Degree(4), topology.Seed(3)) },
		"mesh":   func() core.TopologyReader { return topology.FullMesh(nodes) },
	}
	var out []scenario
	for _, a := range algos {
		for _, tname := range []string{"ring", "random", "mesh"} {
			if a.mesh && tname != "mesh" {
				continue
			}
			for seed := int64(1); seed <= 4; seed++ {
				a, topo, seed := a, topos[tname], seed
				out = append(out, scenario{
					name: fmt.Sprintf("%s/%s/seed=%d", a.name, tname, seed),
					build: func() core.SimConfig {
						cfg := core.SimConfig{
							Nodes: nodes, Topology: topo(), Algorithm: a.new(),
							Delay: &core.SeededDelay{Min: 1, Max: 4}, Seed: seed,
							LogOutput: io.Discard, MaxTime: 400,
						}
						if kind == withFailures {
							cfg.Failures = &core.FailureConfig{NodeFailureRate: 0.3, LinkFailureRate: 0.1,
								FailureDurationMin: 5, FailureDurationMax: 30, FirstFailureAfter: 2}
							cfg.Loss = network.Bernoulli{P: 0.05}
						}
						if kind == withAdversary {
							cfg.Threat = core.ThreatModel{Drop: true, Forge: true, Tamper: true, Replay: true}
							if seed%2 == 0 {
								cfg.Threat = core.ThreatModel{} // the standard model: most actions are refused
							}
							cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: ids[6:], Adversary: &randomAdversary{},
								Budget: core.Budget{Corruptions: 2, Crashes: 1, Delay: seed % 3}}
						}
						return cfg
					},
				})
			}
		}
	}
	return out
}

// signature is the trace of a run as text, one line per record, with the
// node event that caused each record: two runs with the same signature are
// the same execution.
func signature(sim *core.Simulator) []string {
	ns := sim.Nodes()
	var out []string
	for r := range sim.Logger().All() {
		if r.Kind == core.KindRun {
			continue // the configuration header: differs for a replay
		}
		out = append(out, fmt.Sprintf("%d %s", r.Event, r.Entry(ns)))
	}
	return out
}

func run(cfg core.SimConfig) *core.Simulator {
	sim := core.New(cfg)
	sim.Run()
	return sim
}

// firstDifference describes where two signatures differ ("" if they do not).
func firstDifference(a, b []string) string {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return fmt.Sprintf("record %d:\n  %s\n  %s", i, a[i], b[i])
		}
	}
	if len(a) != len(b) {
		return fmt.Sprintf("%d records, then %d", len(a), len(b))
	}
	return ""
}

// kinds runs check on the scenarios of every kind, as subtests; known
// lists the kinds on which a known bug breaks the property (see knownBug).
func kinds(t *testing.T, check func(t *testing.T, sc scenario), known map[int]string) {
	for kind, name := range []string{"plain", "failures", "adversary"} {
		t.Run(name, func(t *testing.T) {
			if why, ok := known[kind]; ok {
				knownBug(t, why[:2], why[3:])
			}
			for _, sc := range propertyScenarios(kind) {
				check(t, sc)
			}
		})
	}
}

// TestPropertyDeterminism: the same configuration gives the same execution.
func TestPropertyDeterminism(t *testing.T) {
	kinds(t, func(t *testing.T, sc scenario) {
		if d := firstDifference(signature(run(sc.build())), signature(run(sc.build()))); d != "" {
			t.Errorf("%s: two runs differ at %s", sc.name, d)
		}
	}, nil)
}

// TestPropertyBatchSize: computing simultaneous events in batches does not
// change the execution (SimConfig.BatchSize).
func TestPropertyBatchSize(t *testing.T) {
	kinds(t, func(t *testing.T, sc scenario) {
		cfg := sc.build()
		cfg.BatchSize = 8
		if d := firstDifference(signature(run(sc.build())), signature(run(cfg))); d != "" {
			t.Errorf("%s: BatchSize 1 and 8 differ at %s", sc.name, d)
		}
	}, map[int]string{
		withFailures:  "B2 a crash in a batch takes effect after later handlers of the batch have run",
		withAdversary: "B2 a crash or corruption in a batch takes effect after later handlers of the batch have run",
	})
}

// TestPropertyTimeNeverGoesBack: the records of a run are in time order.
func TestPropertyTimeNeverGoesBack(t *testing.T) {
	kinds(t, func(t *testing.T, sc scenario) {
		last := int64(0)
		for r := range run(sc.build()).Logger().All() {
			if r.Time < last {
				t.Errorf("%s: %s at t=%d after t=%d", sc.name, r.Kind, r.Time, last)
				return
			}
			last = r.Time
		}
	}, map[int]string{withAdversary: "B1 the adversary sees the previous instant in OnSend; what it injects from there is delivered in the past"})
}

// TestPropertyCrashedNodesRunNothing: between its crash and its recovery a
// node handles no event, sends nothing, sets no timer and emits nothing,
// also when it crashes in the middle of a batch.
func TestPropertyCrashedNodesRunNothing(t *testing.T) {
	acts := map[core.Kind]bool{
		core.KindNodeStart: true, core.KindMsgDeliver: true, core.KindTimerFire: true,
		core.KindMsgSend: true, core.KindTimerSet: true, core.KindOutput: true, core.KindNote: true,
	}
	kinds(t, func(t *testing.T, sc scenario) {
		batched := sc.build()
		batched.BatchSize = 8
		for _, sim := range []*core.Simulator{run(sc.build()), run(batched)} {
			crashed := map[core.NodeID]bool{}
			for r := range sim.Logger().All() {
				switch {
				case r.Kind == core.KindNodeCrash:
					crashed[r.Node] = true
				case r.Kind == core.KindNodeRecover:
					crashed[r.Node] = false
				case acts[r.Kind] && crashed[r.Node]:
					t.Errorf("%s: crashed node %s: %s at t=%d", sc.name, sim.Name(r.Node), r.Kind, r.Time)
					return
				}
			}
		}
	}, map[int]string{withAdversary: "B4 Release brings a crashed node back to life"})
}

// TestPropertyReplay: a run replayed from its decision record is the same
// execution, and does not diverge. (The adversary's choices are not in the
// decision record: runs with an adversary are not replayed.)
func TestPropertyReplay(t *testing.T) {
	for _, kind := range []int{plain, withFailures} {
		for _, sc := range propertyScenarios(kind) {
			rec := run(sc.build())
			d, err := core.DecisionsFrom(rec.Logger().Records())
			if err != nil {
				t.Fatalf("%s: %v", sc.name, err)
			}
			cfg := sc.build()
			cfg.Seed = 999 // the replay takes the recorded one
			cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
			cfg.Replay = d
			rep := run(cfg)
			if why := rep.Divergence(); why != "" {
				t.Errorf("%s: replay diverges: %s", sc.name, why)
				continue
			}
			if diff := firstDifference(signature(rec), signature(rep)); diff != "" {
				t.Errorf("%s: replay differs at %s", sc.name, diff)
			}
		}
	}
}
