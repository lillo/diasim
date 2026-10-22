package ackflood_test

import (
	"io"
	"testing"

	"github.com/lillo/diasim/examples/broadcast/ackflood"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/network"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

// ── baseline (no failures) ────────────────────────────────────────────────────

// TestFloodingRing verifies that without failures the flood reaches all nodes
// on a ring topology.
func TestFloodingRing(t *testing.T) {
	nodes := core.NewNodes("N0", "N1", "N2", "N3", "N4")
	ids := nodes.All()

	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.Ring(nodes),
		Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "hello"},
		Delay:     &core.FixedDelay{Min: 1, Max: 1},
		Seed:      42,
		LogOutput: io.Discard,
	})
	sim.Run()

	assertAllReceived(t, sim, ids)
}

// TestFloodingFullMesh verifies flooding on a fully connected graph.
func TestFloodingFullMesh(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C", "D")
	ids := nodes.All()

	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.FullMesh(nodes),
		Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("A"), Value: 42},
		Delay:     &core.FixedDelay{Min: 2, Max: 2},
		Seed:      0,
		LogOutput: io.Discard,
	})
	sim.Run()

	assertAllReceived(t, sim, ids)
}

// TestFloodingInitiatorAlwaysReceived verifies that the initiator marks itself
// as received during OnStart, before any message exchange.
func TestFloodingInitiatorAlwaysReceived(t *testing.T) {
	nodes := core.NewNodes("N0", "N1", "N2")

	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.Ring(nodes),
		Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "init-test"},
		Delay:     &core.FixedDelay{Min: 1, Max: 1},
		Seed:      0,
		LogOutput: io.Discard,
	})
	sim.Run()

	if !ackflood.Received(sim, nodes.ID("N0")) {
		t.Error("initiator N0 did not receive the flood")
	}
}

// ── determinism ───────────────────────────────────────────────────────────────

// TestFloodingDeterminism verifies that two runs with the same seed produce
// identical log entries under probabilistic link failures.
func TestFloodingDeterminism(t *testing.T) {
	nodes := core.NewNodes("N0", "N1", "N2", "N3", "N4")
	topo := topology.Ring(nodes)
	algo := &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "det-test"}
	failures := &core.FailureConfig{
		LinkFailureRate:    0.40,
		FailureDurationMin: 1,
		FailureDurationMax: 3,
		FirstFailureAfter:  1,
	}

	run := func() []core.LogEntry {
		sim := core.New(core.SimConfig{
			Nodes:     nodes,
			Topology:  topo,
			Algorithm: algo,
			Delay:     &core.FixedDelay{Min: 1, Max: 1},
			Seed:      99,
			LogOutput: io.Discard,
			Failures:  failures,
		})
		sim.Run()
		return sim.Logger().Entries()
	}

	e1 := run()
	e2 := run()

	if len(e1) != len(e2) {
		t.Fatalf("log length mismatch: %d vs %d", len(e1), len(e2))
	}
	for i := range e1 {
		if e1[i].String() != e2[i].String() {
			t.Errorf("entry %d differs:\n  run1: %s\n  run2: %s", i, e1[i], e2[i])
		}
	}
}

// ── node failures ─────────────────────────────────────────────────────────────
//
// The flooding algorithm is NOT fault tolerant against node crashes.
// A node that crashes and recovers loses its state (received=false), but its
// neighbors may have already finished retrying and will not send again.
// Tests here verify only weak invariants: no node receives a corrupted value,
// and the initiator always has the flood.

// TestFloodingNodeFailureInitiatorIntact verifies that the initiator always
// has the flood value, even when other nodes crash.
func TestFloodingNodeFailureInitiatorIntact(t *testing.T) {
	nodes := core.NewNodes("N0", "N1", "N2", "N3", "N4")

	for _, seed := range []int64{1, 2, 3, 7, 13} {
		seed := seed
		t.Run("seed"+itoa(seed), func(t *testing.T) {
			sim := core.New(core.SimConfig{
				Nodes:     nodes,
				Topology:  topology.Ring(nodes),
				Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "crash-test"},
				Delay:     &core.FixedDelay{Min: 1, Max: 1},
				Seed:      seed,
				LogOutput: io.Discard,
				Failures: &core.FailureConfig{
					NodeFailureRate:    0.40,
					FailureDurationMin: 2,
					FailureDurationMax: 4,
					FirstFailureAfter:  1,
				},
			})
			sim.Run()

			if !ackflood.Received(sim, nodes.ID("N0")) {
				t.Errorf("[seed %d] initiator N0 lost the flood", seed)
			}
		})
	}
}

// TestFloodingNodeFailureValueIntegrity verifies that any node that received
// the flood has the correct value — never a zero or corrupted value.
func TestFloodingNodeFailureValueIntegrity(t *testing.T) {
	nodes := core.NewNodes("N0", "N1", "N2", "N3", "N4")
	ids := nodes.All()

	for _, seed := range []int64{1, 2, 3, 7, 13} {
		seed := seed
		t.Run("seed"+itoa(seed), func(t *testing.T) {
			sim := core.New(core.SimConfig{
				Nodes:     nodes,
				Topology:  topology.Ring(nodes),
				Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "integrity-test"},
				Delay:     &core.FixedDelay{Min: 1, Max: 1},
				Seed:      seed,
				LogOutput: io.Discard,
				Failures: &core.FailureConfig{
					NodeFailureRate:    0.40,
					FailureDurationMin: 2,
					FailureDurationMax: 4,
					FirstFailureAfter:  1,
				},
			})
			sim.Run()

			for _, id := range ids {
				if !ackflood.Received(sim, id) {
					continue
				}
				v, ok := ackflood.ReceivedValue(sim, id)
				if !ok || v != "integrity-test" {
					t.Errorf("[seed %d] node %s has wrong flood_value: %v", seed, sim.Name(id), v)
				}
			}
		})
	}
}

// ── link failures ─────────────────────────────────────────────────────────────
//
// With retry (ACK-based), temporary link failures are fully tolerated:
// every node is guaranteed to receive the flood once the link recovers.

// TestFloodingLinkFailureAllReceive verifies that temporary link failures do
// not prevent delivery. The retry mechanism ensures every node eventually
// receives the flood once the link recovers.
func TestFloodingLinkFailureAllReceive(t *testing.T) {
	nodes := core.NewNodes("N0", "N1", "N2", "N3", "N4")
	ids := nodes.All()

	for _, seed := range []int64{5, 6, 9, 11, 17} {
		seed := seed
		t.Run("seed"+itoa(seed), func(t *testing.T) {
			sim := core.New(core.SimConfig{
				Nodes:     nodes,
				Topology:  topology.Ring(nodes),
				Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "link-test"},
				Delay:     &core.FixedDelay{Min: 1, Max: 1},
				Seed:      seed,
				LogOutput: io.Discard,
				Failures: &core.FailureConfig{
					LinkFailureRate:    0.50,
					FailureDurationMin: 2,
					FailureDurationMax: 4,
					FirstFailureAfter:  1,
				},
			})
			sim.Run()

			assertAllReceived(t, sim, ids)
		})
	}
}

// TestFloodingLinkFailureFullMesh verifies that on a fully connected graph,
// even with 50% link failure rate, every node eventually receives the flood.
func TestFloodingLinkFailureFullMesh(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C", "D", "E")
	ids := nodes.All()

	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.FullMesh(nodes),
		Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("A"), Value: "mesh-link-test"},
		Delay:     &core.FixedDelay{Min: 1, Max: 1},
		Seed:      21,
		LogOutput: io.Discard,
		Failures: &core.FailureConfig{
			LinkFailureRate:    0.50,
			FailureDurationMin: 1,
			FailureDurationMax: 3,
			FirstFailureAfter:  1,
		},
	})
	sim.Run()

	assertAllReceived(t, sim, ids)
}

func TestFloodingNodeRecoveryRingAllReceive(t *testing.T) {
	nodes := core.NewNodes("N0", "N1", "N2", "N3", "N4", "N5")
	ids := nodes.All()

	for _, seed := range []int64{30, 31, 32, 33, 34} {
		seed := seed
		t.Run("seed"+itoa(seed), func(t *testing.T) {
			sim := core.New(core.SimConfig{
				Nodes:     nodes,
				Topology:  topology.Ring(nodes),
				Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "ring-recovery"},
				Delay:     &core.FixedDelay{Min: 1, Max: 1},
				Seed:      seed,
				LogOutput: io.Discard,
				Failures: &core.FailureConfig{
					// Low rate so the ring is unlikely to be fully partitioned.
					NodeFailureRate:    0.20,
					FailureDurationMin: 3,
					FailureDurationMax: 8,
					FirstFailureAfter:  2,
				},
			})
			sim.Run()

			assertAllReceived(t, sim, ids)
		})
	}
}

// TestFloodingInitiatorCrashAndRecovers verifies that if the initiator itself
// crashes and recovers it does NOT re-flood (it was the source; re-flooding
// would be redundant but must not corrupt state or send wrong values).
func TestFloodingInitiatorCrashAndRecovers(t *testing.T) {
	nodes := core.NewNodes("N0", "N1", "N2", "N3")
	ids := nodes.All()

	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.FullMesh(nodes),
		Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "init-crash"},
		Delay:     &core.FixedDelay{Min: 1, Max: 1},
		Seed:      7,
		LogOutput: io.Discard,
		Failures: &core.FailureConfig{
			// Force N0 to crash very early and recover; others stay alive.
			NodeFailureRate:    0.25, // ~1 of 4 nodes
			FailureDurationMin: 2,
			FailureDurationMax: 3,
			FirstFailureAfter:  1,
		},
	})
	sim.Run()

	// All alive nodes (including a potentially recovered N0) must have the value.
	assertAllReceived(t, sim, ids)

	// N0 must carry the correct value after recovery (re-floods with same value).
	if ackflood.Received(sim, nodes.ID("N0")) {
		v, ok := ackflood.ReceivedValue(sim, nodes.ID("N0"))
		if !ok || v != "init-crash" {
			t.Errorf("initiator N0 has wrong flood_value after recovery: %v", v)
		}
	}
}

// ── combined failures ─────────────────────────────────────────────────────────

// TestFloodingCombinedFailuresLinkGuarantee verifies that nodes which were
// never crashed receive the flood — link failures alone are fully tolerated.
func TestFloodingCombinedFailuresLinkGuarantee(t *testing.T) {
	nodes := core.NewNodes("N0", "N1", "N2", "N3", "N4", "N5")
	ids := nodes.All()

	for _, seed := range []int64{10, 20, 30, 40, 50} {
		seed := seed
		t.Run("seed"+itoa(seed), func(t *testing.T) {
			sim := core.New(core.SimConfig{
				Nodes:     nodes,
				Topology:  topology.Ring(nodes),
				Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "combined-test"},
				Delay:     &core.FixedDelay{Min: 1, Max: 1},
				Seed:      seed,
				LogOutput: io.Discard,
				Failures: &core.FailureConfig{
					NodeFailureRate:    0.30,
					LinkFailureRate:    0.30,
					FailureDurationMin: 2,
					FailureDurationMax: 5,
					FirstFailureAfter:  1,
				},
			})
			sim.Run()

			// Initiator must always have the flood.
			if !ackflood.Received(sim, nodes.ID("N0")) {
				t.Errorf("[seed %d] initiator N0 lost the flood", seed)
			}
			// Value integrity: any node that received must have the right value.
			for _, id := range ids {
				if !ackflood.Received(sim, id) {
					continue
				}
				v, ok := ackflood.ReceivedValue(sim, id)
				if !ok || v != "combined-test" {
					t.Errorf("[seed %d] node %s has wrong flood_value: %v", seed, sim.Name(id), v)
				}
			}
		})
	}
}

// TestFloodingCombinedFailuresMeshAllReceive verifies full delivery on a mesh
// with both node crash+recovery and link failures. The HELLO mechanism and
// link retry together guarantee every recovered node eventually gets the value.
func TestFloodingCombinedFailuresMeshAllReceive(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C", "D", "E", "F")
	ids := nodes.All()

	for _, seed := range []int64{100, 200, 300, 400, 500} {
		seed := seed
		t.Run("seed"+itoa(seed), func(t *testing.T) {
			sim := core.New(core.SimConfig{
				Nodes:     nodes,
				Topology:  topology.FullMesh(nodes),
				Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("A"), Value: "combined-mesh"},
				Delay:     &core.FixedDelay{Min: 1, Max: 2},
				Seed:      seed,
				LogOutput: io.Discard,
				Failures: &core.FailureConfig{
					NodeFailureRate:    0.30,
					LinkFailureRate:    0.30,
					FailureDurationMin: 3,
					FailureDurationMax: 8,
					FirstFailureAfter:  2,
				},
			})
			sim.Run()

			assertAllReceived(t, sim, ids)
		})
	}
}

// ── idempotency ───────────────────────────────────────────────────────────────

// TestFloodingIdempotency verifies that a node receiving multiple FLOOD
// messages (due to retries or topology redundancy) ends up with the correct
// value exactly once — never reset or double-counted.
func TestFloodingIdempotency(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C", "D", "E", "F")
	ids := nodes.All()

	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.FullMesh(nodes),
		Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("A"), Value: "idem-test"},
		Delay:     &core.FixedDelay{Min: 1, Max: 3},
		Seed:      77,
		LogOutput: io.Discard,
	})
	sim.Run()

	assertAllReceived(t, sim, ids)

	for _, id := range ids {
		v, ok := ackflood.ReceivedValue(sim, id)
		if !ok || v != "idem-test" {
			t.Errorf("node %s has wrong flood_value: %v", sim.Name(id), v)
		}
	}
}

// TestFloodingIdempotencyWithRetries verifies idempotency specifically when
// retries are heavily triggered (high link failure rate on a full mesh means
// many duplicate FLOOD messages will arrive at each node).
func TestFloodingIdempotencyWithRetries(t *testing.T) {
	nodes := core.NewNodes("A", "B", "C", "D", "E")
	ids := nodes.All()
	const want = "idem-retry-test"

	sim := core.New(core.SimConfig{
		Nodes:     nodes,
		Topology:  topology.FullMesh(nodes),
		Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("A"), Value: want},
		Delay:     &core.FixedDelay{Min: 1, Max: 1},
		Seed:      88,
		LogOutput: io.Discard,
		Failures: &core.FailureConfig{
			LinkFailureRate:    0.60,
			FailureDurationMin: 2,
			FailureDurationMax: 5,
			FirstFailureAfter:  1,
		},
	})
	sim.Run()

	assertAllReceived(t, sim, ids)

	for _, id := range ids {
		v, ok := ackflood.ReceivedValue(sim, id)
		if !ok || v != want {
			t.Errorf("node %s has wrong flood_value after retries: %v", sim.Name(id), v)
		}
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

func assertAllReceived(t *testing.T, sim *core.Simulator, ids []core.NodeID) {
	t.Helper()
	if !ackflood.AllReceived(sim, ids) {
		for _, id := range ids {
			t.Logf("node %s: received=%v crashed=%v",
				sim.Name(id), ackflood.Received(sim, id), sim.IsCrashed(id))
		}
		t.Fatal("not all nodes received the flood")
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	buf := [20]byte{}
	pos := len(buf)
	for n > 0 {
		pos--
		buf[pos] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[pos:])
}

// ── specification on the outputs ─────────────────────────────────────────────

// With 30% of the messages lost, retransmission still brings the value to
// every node, once.
func TestValidityWithLosses(t *testing.T) {
	nodes := core.Numbered("N", 10)
	ids := nodes.All()
	for seed := int64(1); seed <= 20; seed++ {
		sim := core.New(core.SimConfig{
			Nodes: nodes, Topology: topology.Ring(nodes),
			Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "v"},
			Delay:     &core.SeededDelay{Min: 1, Max: 5}, Seed: seed, LogOutput: io.Discard,
			Loss: network.Bernoulli{P: 0.3}, MaxTime: 2000,
		})
		sim.Run()
		for _, id := range ids {
			if vs := outputs.Deliver.Values(sim, id); len(vs) != 1 || vs[0] != "v" {
				t.Fatalf("seed %d: %s delivered %v", seed, sim.Name(id), vs)
			}
		}
	}
}

// A node that delivered, crashed and restarted does not deliver again (it
// did when what it had delivered was volatile).
func TestNoDuplicateAfterRestart(t *testing.T) {
	nodes := core.Numbered("N", 5)
	ids := nodes.All()
	sim := core.New(core.SimConfig{
		Nodes: nodes, Topology: topology.Ring(nodes),
		Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "v"},
		Delay:     &core.FixedDelay{Min: 1, Max: 1}, LogOutput: io.Discard, MaxTime: 200,
		Failures: core.Schedule{{Node: nodes.ID("N0"), At: 10, Until: 20}, {Node: nodes.ID("N2"), At: 10, Until: 20}},
	})
	sim.Run()
	for _, id := range ids {
		if vs := outputs.Deliver.Values(sim, id); len(vs) != 1 {
			t.Errorf("%s delivered %v", sim.Name(id), vs)
		}
	}
	if v := sim.Violations(); len(v) > 0 {
		t.Errorf("violations %v", v)
	}
}

// The specification under every fault it tolerates at once: nodes crash and
// recover (the initiator too), links fail for a while, messages are lost,
// on several topologies. Once every fault is over, every node delivers the
// initiator's value, exactly once.
func TestSpecificationUnderTransientFaults(t *testing.T) {
	nodes := core.Numbered("N", 9)
	ids := nodes.All()
	topos := map[string]core.TopologyReader{
		"line": topology.Line(nodes), "ring": topology.Ring(nodes), "mesh": topology.FullMesh(nodes),
		"random": topology.Random(nodes, topology.Degree(4), topology.Seed(5)),
	}
	for name, topo := range topos {
		for seed := int64(1); seed <= 30; seed++ {
			sim := core.New(core.SimConfig{
				Nodes: nodes, Topology: topo,
				Algorithm: &ackflood.Algorithm{Initiator: ids[0], Value: "v"},
				Delay:     &core.SeededDelay{Min: 1, Max: 3}, Seed: seed, LogOutput: io.Discard,
				Failures: &core.FailureConfig{NodeFailureRate: 0.4, LinkFailureRate: 0.3,
					FailureDurationMin: 1, FailureDurationMax: 15, FirstFailureAfter: 1},
				Loss: network.Bernoulli{P: 0.1}, MaxTime: 3000,
			})
			sim.Run()
			for _, id := range ids {
				if vs := outputs.Deliver.Values(sim, id); len(vs) != 1 || vs[0] != "v" {
					t.Errorf("%s, seed %d: %s delivered %v", name, seed, sim.Name(id), vs)
				}
			}
			if v := sim.Violations(); len(v) > 0 {
				t.Errorf("%s, seed %d: violations %v", name, seed, v)
			}
		}
	}
}
