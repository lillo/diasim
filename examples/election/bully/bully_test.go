package bully_test

import (
	"io"
	"sort"
	"testing"

	"diasim/examples/election/bully"
	"diasim/pkg/core"
	"diasim/pkg/topology"
)

func config(n int) core.SimConfig {
	ids := core.IDs("N", n)
	return core.SimConfig{
		Nodes: ids, Topology: topology.FullMesh(ids),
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
		var got []core.NodeID
		for _, id := range ids {
			got = append(got, bully.Leader(sim, id))
		}
		t.Fatalf("%s: not every correct process recognises %s: %v", what, h, got)
	}
	if ls := bully.Leaders(sim, ids); len(ls) != 1 || ls[0] != h {
		t.Fatalf("%s: leaders %v, want [%s]", what, ls, h)
	}
}

func TestElectsHighest(t *testing.T) {
	for _, n := range []int{2, 3, 5, 8} {
		for seed := int64(1); seed <= 30; seed++ {
			cfg := config(n)
			cfg.Seed = seed
			checkElected(t, run(cfg), cfg.Nodes, "no failures")
		}
	}
}

func TestCrashedHighestReplaced(t *testing.T) {
	for k := 1; k <= 3; k++ {
		for seed := int64(1); seed <= 20; seed++ {
			cfg := config(6)
			cfg.Seed = seed
			crashes := map[core.NodeID]int64{}
			for _, id := range cfg.Nodes[6-k:] {
				crashes[id] = 1
			}
			cfg.ScheduledCrashes = crashes
			checkElected(t, run(cfg), cfg.Nodes, "top crashed at start")
		}
	}
}

// The leader keeps sending heartbeats, so its crash is detected at any time
// (the old example stopped them once "done", and nothing was ever noticed).
func TestLeaderCrashDetected(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		cfg := config(5)
		cfg.Seed = seed
		cfg.ScheduledCrashes = map[core.NodeID]int64{"N4": 300}
		sim := run(cfg)
		checkElected(t, sim, cfg.Nodes, "leader crashed at 300")
		if bully.Leader(sim, "N0") != "N3" {
			t.Fatalf("seed %d: N0 follows %s", seed, bully.Leader(sim, "N0"))
		}
	}
}

func TestRecoveries(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		// The highest process recovers and takes over.
		cfg := config(5)
		cfg.Seed = seed
		cfg.ScheduledCrashes = map[core.NodeID]int64{"N4": 1}
		cfg.ScheduledRecoveries = map[core.NodeID]int64{"N4": 300}
		checkElected(t, run(cfg), cfg.Nodes, "highest recovers")
		// A middle process recovers and learns the leader.
		cfg = config(5)
		cfg.Seed = seed
		cfg.ScheduledCrashes = map[core.NodeID]int64{"N2": 200}
		cfg.ScheduledRecoveries = map[core.NodeID]int64{"N2": 300}
		checkElected(t, run(cfg), cfg.Nodes, "middle recovers")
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
		if k := maxLeaders(run(cfg), cfg.Nodes); k > 1 {
			t.Fatalf("seed %d, within the bound: %d leaders at once", seed, k)
		}
	}
	cfg := config(5)
	cfg.Delay = slowLink{"N3", "N4"}
	if k := maxLeaders(run(cfg), cfg.Nodes); k < 2 {
		t.Errorf("beyond the bound: at most %d leader at once, want two", k)
	}
}
