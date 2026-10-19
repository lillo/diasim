package bench

import (
	"testing"

	"github.com/lillo/diasim/pkg/core"
)

// The Go benchmarks: one per scenario, at sizes that take at most a few
// seconds per iteration. Compare two versions of the simulator with
//
//	go test ./internal/bench -run '^$' -bench . -count 10 > old.txt
//	(change the code)
//	go test ./internal/bench -run '^$' -bench . -count 10 > new.txt
//	benchstat old.txt new.txt
//
// Each benchmark reports, besides the time and allocations of a run, the
// events per run and the nanoseconds per event. Building the topology is
// left out of the timing: cmd/benchmark measures it separately.
var benchmarks = []Scenario{
	{Algorithm: "flood", Topology: "ring", N: 10_000},
	{Algorithm: "flood", Topology: "ring", N: 100_000},
	{Algorithm: "flood", Topology: "random", N: 10_000},
	{Algorithm: "flood", Topology: "random", N: 100_000},
	{Algorithm: "flood", Topology: "mesh", N: 1_000},
	{Algorithm: "bracha", Topology: "mesh", N: 31},
	{Algorithm: "bracha", Topology: "mesh", N: 100},
	{Algorithm: "raft", Topology: "mesh", N: 31},
	{Algorithm: "raft", Topology: "mesh", N: 100},
}

func BenchmarkScenario(b *testing.B) {
	for _, s := range benchmarks {
		s.Seed = 1
		b.Run(s.String(), func(b *testing.B) {
			nodes := core.Numbered("N", s.N)
			topo := s.Graph(nodes)
			b.ReportAllocs()
			b.ResetTimer()
			events := 0
			for range b.N {
				cfg, done := s.Config(nodes, topo)
				sim := core.New(cfg)
				events = sim.Run()
				if !done(sim) {
					b.Fatalf("%v did not reach its goal", s)
				}
			}
			b.ReportMetric(float64(events), "events/run")
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(events), "ns/event")
		})
	}
}

// TestScenarios checks that every scenario, at a small size, is valid and
// reaches its goal, so that a benchmark measures runs that work.
func TestScenarios(t *testing.T) {
	for _, alg := range Algorithms {
		for _, top := range Topologies {
			s := Scenario{Algorithm: alg, Topology: top, N: 31, Seed: 1}
			if s.Validate() != nil {
				continue
			}
			nodes := core.Numbered("N", s.N)
			cfg, done := s.Config(nodes, s.Graph(nodes))
			sim := core.New(cfg)
			if sim.Run() == 0 || !done(sim) {
				t.Errorf("%v did not reach its goal", s)
			}
		}
	}
	if (Scenario{Algorithm: "raft", Topology: "ring", N: 5}).Validate() == nil {
		t.Error("raft on a ring should be refused")
	}
}
