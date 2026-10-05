package naiveflood_test

import (
	"io"
	"testing"

	"diasim/examples/broadcast/naiveflood"
	"diasim/pkg/adversary"
	"diasim/pkg/core"
	"diasim/pkg/outputs"
	"diasim/pkg/topology"
)

func config(ids []core.NodeID, topo core.TopologyReader) core.SimConfig {
	return core.SimConfig{
		Nodes: ids, Topology: topo,
		Algorithm: &naiveflood.Algorithm{Initiator: ids[0], Value: "v"},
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
	ids := core.IDs("N", 12)
	for name, topo := range map[string]core.TopologyReader{
		"ring": topology.Ring(ids), "mesh": topology.FullMesh(ids), "line": topology.Line(ids),
	} {
		for seed := int64(1); seed <= 20; seed++ {
			cfg := config(ids, topo)
			cfg.Seed = seed
			sim := run(cfg)
			if !naiveflood.AllReceived(sim, ids) {
				t.Fatalf("%s seed %d: not every node delivered", name, seed)
			}
			for _, id := range ids {
				if vs := outputs.Deliver.Values(sim, id); len(vs) != 1 || vs[0] != "v" {
					t.Fatalf("%s seed %d: %s delivered %v", name, seed, id, vs)
				}
			}
			edges := 0
			for _, id := range ids {
				edges += len(topo.Neighbors(id))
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
	ids := core.IDs("N", 6)
	cfg := config(ids, topology.Line(ids))
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.ScheduledCrashes = map[core.NodeID]int64{"N2": 1}
	cfg.ScheduledRecoveries = map[core.NodeID]int64{"N2": 10}
	sim := run(cfg)
	for _, id := range ids[2:] {
		if naiveflood.Received(sim, id) {
			t.Errorf("%s delivered, the value cannot reach it", id)
		}
	}
}

// A node that delivered, crashed and restarted does not deliver again.
func TestNoDuplicateAfterRestart(t *testing.T) {
	ids := core.IDs("N", 6)
	cfg := config(ids, topology.Ring(ids))
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.ScheduledCrashes = map[core.NodeID]int64{"N0": 5, "N1": 5}
	cfg.ScheduledRecoveries = map[core.NodeID]int64{"N0": 8, "N1": 8}
	sim := run(cfg)
	for _, id := range ids {
		if vs := outputs.Deliver.Values(sim, id); len(vs) != 1 {
			t.Errorf("%s delivered %v", id, vs)
		}
	}
	if v := sim.Violations(); len(v) > 0 {
		t.Errorf("violations %v", v)
	}
}

// No integrity: a Byzantine node that forwards a value of its own gets it
// delivered by the nodes it reaches first.
func TestByzantineForwarderBreaksIntegrity(t *testing.T) {
	ids := core.IDs("N", 6)
	cfg := config(ids, topology.Line(ids))
	cfg.Delay = &core.FixedDelay{Min: 1, Max: 1}
	cfg.Byzantine = &core.ByzantineConfig{FixedByzantineNodes: []core.NodeID{"N2"},
		Adversary: adversary.Intercept(adversary.Corrupting{CorruptedValue: naiveflood.Msg{Value: "fake"}})}
	sim := run(cfg)
	for _, id := range ids[3:] {
		if v, _ := naiveflood.ReceivedValue(sim, id); v != "fake" {
			t.Errorf("%s delivered %v, the Byzantine N2 forwards fake", id, v)
		}
	}
}
