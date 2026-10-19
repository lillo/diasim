package bully_test

import (
	"io"
	"sort"
	"testing"

	"github.com/lillo/diasim/examples/election/bully"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/topology"
)

func config(n int) core.SimConfig {
	nodes := core.Numbered("N", n)
	ids := nodes.All()
	return core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
		Algorithm: &bully.Algorithm{Cluster: ids, MaxDelay: 10},
		Delay:     &core.SeededDelay{Min: 1, Max: 10}, LogOutput: io.Discard, MaxTime: 1500,
	}
}

func run(cfg core.SimConfig) *core.Simulator {
	sim := core.New(cfg)
	sim.Run()
	return sim
}

// checkElected: at the end every correct process recognises the highest
// correct process, which is the only one believing to lead.
func checkElected(t *testing.T, sim *core.Simulator, ids []core.NodeID, what string) {
	t.Helper()
	h := bully.HighestCorrect(sim, ids)
	if !bully.Elected(sim, ids) {
		var got []string
		for _, id := range ids {
			got = append(got, sim.Name(bully.Leader(sim, id)))
		}
		t.Fatalf("%s: not every correct process recognises %s: %v", what, sim.Name(h), got)
	}
	if ls := bully.Leaders(sim, ids); len(ls) != 1 || ls[0] != h {
		var got []string
		for _, l := range ls {
			got = append(got, sim.Name(l))
		}
		t.Fatalf("%s: leaders %v, want [%s]", what, got, sim.Name(h))
	}
}

func TestElectsHighest(t *testing.T) {
	for _, n := range []int{2, 3, 5, 8} {
		for seed := int64(1); seed <= 30; seed++ {
			cfg := config(n)
			cfg.Seed = seed
			checkElected(t, run(cfg), cfg.Nodes.All(), "no failures")
		}
	}
}

func TestCrashedHighestReplaced(t *testing.T) {
	for k := 1; k <= 3; k++ {
		for seed := int64(1); seed <= 20; seed++ {
			cfg := config(6)
			cfg.Seed = seed
			crashes := core.Schedule{}
			for _, id := range cfg.Nodes.All()[6-k:] {
				crashes = append(crashes, core.Outage{Node: id, At: 1})
			}
			cfg.Failures = crashes
			checkElected(t, run(cfg), cfg.Nodes.All(), "top crashed at start")
		}
	}
}

// The leader keeps sending heartbeats, so its crash is detected at any time
// (the old example stopped them once "done", and nothing was ever noticed).
func TestLeaderCrashDetected(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		cfg := config(5)
		cfg.Seed = seed
		cfg.Failures = core.Schedule{{Node: cfg.Nodes.ID("N4"), At: 300}}
		sim := run(cfg)
		checkElected(t, sim, cfg.Nodes.All(), "leader crashed at 300")
		if l := bully.Leader(sim, cfg.Nodes.ID("N0")); l != cfg.Nodes.ID("N3") {
			t.Fatalf("seed %d: N0 follows %s", seed, sim.Name(l))
		}
	}
}

func TestRecoveries(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		// The highest process recovers and takes over.
		cfg := config(5)
		cfg.Seed = seed
		cfg.Failures = core.Schedule{{Node: cfg.Nodes.ID("N4"), At: 1, Until: 300}}
		checkElected(t, run(cfg), cfg.Nodes.All(), "highest recovers")
		// A middle process recovers and learns the leader.
		cfg = config(5)
		cfg.Seed = seed
		cfg.Failures = core.Schedule{{Node: cfg.Nodes.ID("N2"), At: 200, Until: 300}}
		checkElected(t, run(cfg), cfg.Nodes.All(), "middle recovers")
	}
}

// slowLink delays one link beyond the bound the algorithm assumes.
type slowLink struct{ a, b core.NodeID }

func (s slowLink) Delay(from, to core.NodeID, _ any) int64 {
	if (from == s.a && to == s.b) || (from == s.b && to == s.a) {
		return 40
	}
	return 1
}

// maxLeaders is the largest number of processes believing to lead at the
// same time during the run.
func maxLeaders(sim *core.Simulator, ids []core.NodeID) int {
	type change struct {
		t    int64
		node core.NodeID
		lead bool
	}
	var cs []change
	for _, id := range ids {
		for _, e := range sim.Emissions(id) {
			if e.Name == "leader" {
				cs = append(cs, change{e.Time, id, e.Value == id})
			}
		}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].t < cs[j].t })
	leading, max := map[core.NodeID]bool{}, 0
	for i := 0; i < len(cs); {
		t := cs[i].t
		for ; i < len(cs) && cs[i].t == t; i++ {
			leading[cs[i].node] = cs[i].lead
		}
		k := 0
		for _, l := range leading {
			if l {
				k++
			}
		}
		if k > max {
			max = k
		}
	}
	return max
}

// The synchrony assumption matters: within the bound there is never more
// than one leader at a time; with one link four times slower than the
// bound, two processes believe to lead at once.
func TestSynchronyAssumption(t *testing.T) {
	// (Without crashes: emissions do not record them, so a crashed leader
	// would still count as leading.)
	for seed := int64(1); seed <= 50; seed++ {
		cfg := config(5)
		cfg.Seed = seed
		if k := maxLeaders(run(cfg), cfg.Nodes.All()); k > 1 {
			t.Fatalf("seed %d, within the bound: %d leaders at once", seed, k)
		}
	}
	cfg := config(5)
	cfg.Delay = slowLink{cfg.Nodes.ID("N3"), cfg.Nodes.ID("N4")}
	if k := maxLeaders(run(cfg), cfg.Nodes.All()); k < 2 {
		t.Errorf("beyond the bound: at most %d leader at once, want two", k)
	}
}
