// Package bench defines the scenarios of DIASIM's performance benchmarks.
// They are shared by cmd/benchmark, which sweeps sizes and measures time,
// events per second and peak memory, and by the Go benchmarks of this
// package (go test -bench), which compare the simulator before and after a
// change with benchstat.
//
// A scenario is an algorithm on a topology of n nodes. Every run discards
// its trace (SimConfig.DiscardTrace) and prints nothing, so what is measured
// is the simulator, not the logging.
package bench

import (
	"fmt"
	"io"
	"math/rand/v2"
	"slices"

	"github.com/lillo/diasim/examples/broadcast/bracha"
	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/examples/consensus/raft"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
	"github.com/lillo/diasim/pkg/topology"
)

// Algorithms and Topologies are the names a Scenario accepts.
var (
	Algorithms = []string{"flood", "bracha", "raft"}
	Topologies = []string{"ring", "random", "mesh"}
)

// RaftValues is the number of client values a Raft scenario replicates.
const RaftValues = 10

// Scenario is one benchmark: an algorithm on a topology of N nodes.
//
//   - flood: naive flooding from N0 (examples/broadcast/naiveflood), on any
//     topology;
//   - bracha: Bracha's broadcast from N0 with F = (N-1)/3 and no faults, on
//     a full mesh only;
//   - raft: Raft replicating RaftValues values, until every node committed
//     them, on a full mesh only, with an election timeout that grows with n.
//
// The topologies: ring; random, a ring plus three random links per node
// (average degree about 8, connected); mesh, the full mesh. Delays are
// drawn per message, uniformly in [1, 5].
type Scenario struct {
	Algorithm string
	Topology  string
	N         int
	Seed      int64
}

func (s Scenario) String() string {
	return fmt.Sprintf("%s/%s/n=%d", s.Algorithm, s.Topology, s.N)
}

// Validate reports an unknown algorithm or topology, or a combination that
// the algorithm does not support.
func (s Scenario) Validate() error {
	if !slices.Contains(Algorithms, s.Algorithm) {
		return fmt.Errorf("unknown algorithm %q (want one of %v)", s.Algorithm, Algorithms)
	}
	if !slices.Contains(Topologies, s.Topology) {
		return fmt.Errorf("unknown topology %q (want one of %v)", s.Topology, Topologies)
	}
	if s.Algorithm != "flood" && s.Topology != "mesh" {
		return fmt.Errorf("%s runs on a full mesh only", s.Algorithm)
	}
	if s.N < 2 {
		return fmt.Errorf("n = %d: at least 2 nodes", s.N)
	}
	return nil
}

// Graph builds the topology of the scenario over nodes.
func (s Scenario) Graph(nodes core.Nodes) core.TopologyReader {
	switch s.Topology {
	case "ring":
		return topology.Ring(nodes)
	case "mesh":
		return topology.FullMesh(nodes)
	default:
		return randomGraph(nodes, s.Seed)
	}
}

// randomGraph is a ring, so that it is connected, plus three links from
// every node to random others, in both directions.
func randomGraph(nodes core.Nodes, seed int64) *topology.Graph {
	g := topology.Ring(nodes)
	ids := nodes.All()
	r := rand.New(rand.NewPCG(uint64(seed), 0x5ca1e))
	n := len(ids)
	for _, a := range ids {
		for range 3 {
			b := ids[r.IntN(n)]
			if b != a && !g.HasEdge(a, b) {
				g.AddBiEdge(a, b)
			}
		}
	}
	return g
}

// Config is the simulation of the scenario on nodes and topo; done says,
// after the run, whether it reached its goal (every node delivered, or
// committed every value).
func (s Scenario) Config(nodes core.Nodes, topo core.TopologyReader) (cfg core.SimConfig, done func(*core.Simulator) bool) {
	ids := nodes.All()
	cfg = core.SimConfig{
		Nodes:        nodes,
		Topology:     topo,
		Delay:        &core.SeededDelay{Min: 1, Max: 5},
		Seed:         s.Seed,
		DiscardTrace: true,
		LogOutput:    io.Discard,
	}
	switch s.Algorithm {
	case "flood":
		cfg.Algorithm = &naiveflood.Algorithm{Initiator: ids[0], Value: "v"}
		done = func(sim *core.Simulator) bool { return naiveflood.AllReceived(sim, ids) }
	case "bracha":
		cfg.Algorithm = &bracha.Algorithm{Cluster: ids, Broadcaster: ids[0], Value: "v", F: (len(ids) - 1) / 3}
		done = func(sim *core.Simulator) bool { return len(outputs.Deliver.Last(sim)) == len(ids) }
	case "raft":
		values := make([]any, RaftValues)
		for i := range values {
			values[i] = fmt.Sprintf("v%d", i)
		}
		// The election timeout is 10 times the largest delay, as the example
		// asks, and at least n/5: with n servers and too few instants to
		// draw a timeout from, many time out together, the votes keep
		// splitting and no leader is elected (n = 1000 with a timeout of 50:
		// almost 2000 terms in 10^5 units of time, and no value committed).
		cfg.Algorithm = &raft.Algorithm{Cluster: ids, Initiator: ids[0], Values: values,
			ElectionTimeout: max(50, int64(len(ids)/5))}
		cfg.StopWhen = raft.Done(ids, values) // a leader never stops its heartbeats
		cfg.MaxTime = 100_000
		done = func(sim *core.Simulator) bool { return raft.AllCommitted(sim, ids, values) }
	}
	return cfg, done
}
