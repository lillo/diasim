package naiveflood_test

import (
	"io"
	"testing"

	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

func config(nodes core.Nodes, topo core.TopologyReader) core.SimConfig {
	return core.SimConfig{
		Nodes: nodes, Topology: topo,
		Algorithm: &naiveflood.Algorithm{Initiator: nodes.ID("N0"), Value: "v"},
		Delay:     &core.SeededDelay{Min: 1, Max: 8}, LogOutput: io.Discard, MaxTime: 500,
	}
}

func run(cfg core.SimConfig) *core.Simulator {
	sim := core.New(cfg)
	sim.Run()
	return sim
}

// On a reliable connected network every node delivers the value once, and
// at most two messages cross each link.
func TestValidityOnReliableNetwork(t *testing.T) {
	nodes := core.Numbered("N", 12)
	ids := nodes.All()
	for name, topo := range map[string]core.TopologyReader{
		"ring": topology.Ring(nodes), "mesh": topology.FullMesh(nodes), "line": topology.Line(nodes),
	} {
		for seed := int64(1); seed <= 20; seed++ {
			cfg := config(nodes, topo)
			cfg.Seed = seed
			sim := run(cfg)
			if !naiveflood.AllReceived(sim, ids) {
				t.Fatalf("%s seed %d: not every node delivered", name, seed)
			}
			for _, id := range ids {
				if vs := outputs.Deliver.Values(sim, id); len(vs) != 1 || vs[0] != "v" {
					t.Fatalf("%s seed %d: %s delivered %v", name, seed, sim.Name(id), vs)
				}
			}
			edges := 0
			for _, id := range ids {
				edges += topo.Degree(id)
			}
			if sent := len(sim.Logger().Records()); sent == 0 || countSends(sim) > edges {
				t.Fatalf("%s: %d messages for %d directed links", name, countSends(sim), edges)
			}
		}
	}
}

func countSends(sim *core.Simulator) int {
	k := 0
	for _, r := range sim.Logger().Records() {
		if r.Kind == core.KindMsgSend {
			k++
		}
	}
	return k
}

// No retransmission: on a line, a node that is down when the value goes by
// cuts off every node behind it, also after it recovers.
func TestNoRecoveryOfMissedValue(t *testing.T) {
	nodes := core.Numbered("N", 6)
	ids := nodes.All()
	cfg := config(nodes, topology.Line(nodes))
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.Failures = core.Schedule{{Node: nodes.ID("N2"), At: 1, Until: 10}}
	sim := run(cfg)
	for _, id := range ids[2:] {
		if naiveflood.Received(sim, id) {
			t.Errorf("%s delivered, the value cannot reach it", sim.Name(id))
		}
	}
}

// A node that delivered, crashed and restarted does not deliver again.
func TestNoDuplicateAfterRestart(t *testing.T) {
	nodes := core.Numbered("N", 6)
	ids := nodes.All()
	cfg := config(nodes, topology.Ring(nodes))
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.Failures = core.Schedule{{Node: nodes.ID("N0"), At: 5, Until: 8}, {Node: nodes.ID("N1"), At: 5, Until: 8}}
	sim := run(cfg)
	for _, id := range ids {
		if vs := outputs.Deliver.Values(sim, id); len(vs) != 1 {
			t.Errorf("%s delivered %v", sim.Name(id), vs)
		}
	}
	if v := sim.Violations(); len(v) > 0 {
		t.Errorf("violations %v", v)
	}
}

// No integrity: a Byzantine node that forwards a value of its own gets it
// delivered by the nodes it reaches first.
func TestByzantineForwarderBreaksIntegrity(t *testing.T) {
	nodes := core.Numbered("N", 6)
	ids := nodes.All()
	cfg := config(nodes, topology.Line(nodes))
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: nodes.IDs("N2"),
		Adversary: adversary.Intercept(adversary.Corrupting{CorruptedValue: naiveflood.Msg{Value: "fake"}})}
	sim := run(cfg)
	for _, id := range ids[3:] {
		if v, _ := naiveflood.ReceivedValue(sim, id); v != "fake" {
			t.Errorf("%s delivered %v, the Byzantine N2 forwards fake", sim.Name(id), v)
		}
	}
}
