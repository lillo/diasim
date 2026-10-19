// Package diasim is DIASIM, a deterministic discrete-event simulator for
// studying and teaching distributed algorithms. This package holds no code:
// the simulator is in the packages under pkg.
//
//   - pkg/core: the simulator — algorithms, nodes, messages, timers,
//     failures, Byzantine nodes, the trace and its replay;
//   - pkg/topology, pkg/network, pkg/faults, pkg/adversary: what a run is
//     made of — graphs, loss models, crash schedules, adversaries;
//   - pkg/outputs, pkg/metrics: the outputs of the algorithms and the
//     measures computed on them;
//   - pkg/experiment, pkg/stats: experiment campaigns over many runs;
//   - pkg/trace: traces as JSON Lines, and a view grouped by step.
//
// A first simulation, naive flooding on a ring of five nodes:
//
//	nodes := core.Numbered("N", 5)
//	sim := core.New(core.SimConfig{
//		Nodes:     nodes,
//		Topology:  topology.Ring(nodes),
//		Algorithm: &Flood{Initiator: nodes.ID("N0")},
//		Delay:     &core.SeededDelay{Min: 1, Max: 5},
//		Seed:      42,
//	})
//	sim.Run()
//
// The complete example is in pkg/core (go doc github.com/lillo/diasim/pkg/core),
// and the tutorial in docs/tutorial starts from it.
package diasim
