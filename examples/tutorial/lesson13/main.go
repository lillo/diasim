// Lesson 13 of the tutorial (docs/tutorial/13-how-many-faults.md): up to
// how many faulty nodes each algorithm works, read from a grid. The
// thresholds are computed from the runs by thresholds.py.
package main

import (
	"fmt"
	"os"

	"github.com/lillo/diasim/examples/broadcast/ackflood"
	"github.com/lillo/diasim/examples/broadcast/bracha"
	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/experiment"
	"github.com/lillo/diasim/pkg/faults"
	"github.com/lillo/diasim/pkg/metrics"
	"github.com/lillo/diasim/pkg/topology"
)

// run is the run of a scenario, as in lesson 11.
func run(s experiment.Scenario) core.SimConfig {
	nodes := core.Numbered("N", s.Int("n"))
	ids := nodes.All()
	cfg := core.SimConfig{
		Nodes:    nodes,
		Topology: topology.FullMesh(nodes),
		Delay:    &core.SeededDelay{Min: 1, Max: 10},
		MaxTime:  300,
	}

	switch a := s.String("algorithm"); a {
	case "naive":
		cfg.Algorithm = &naiveflood.Algorithm{Initiator: nodes.ID("N0"), Value: "hello"}
	case "reliable":
		cfg.Algorithm = &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "hello", RetryInterval: 21}
	case "bracha":
		cfg.Algorithm = &bracha.Algorithm{Broadcaster: nodes.ID("N0"), Value: "hello", F: (len(ids) - 1) / 3}
	default:
		panic("unknown algorithm " + a)
	}

	faulty := ids[len(ids)-s.Int("f"):]
	switch fl := s.String("failure"); fl {
	case "crash":
		cfg.Failures = faults.Crash(faulty, 1)
	case "liar":
		cfg.Byzantine = &core.ByzantineConfig{
			FixedByzantineNodes: faulty,
			Adversary:           adversary.Intercept(liar{Value: "evil"}),
		}
	default:
		panic("unknown failure " + fl)
	}
	return cfg
}

// liar is the liar of lesson 8, for the messages of the three algorithms:
// every value its node sends becomes Value.
type liar struct{ Value any }

func (l liar) InterceptSend(_ core.NodeID, a core.Action, _ []core.NodeID, _ *core.Rand) []core.Action {
	switch m := a.Payload().(type) {
	case naiveflood.Msg:
		m.Value = l.Value
		a = a.WithPayload(m)
	case ackflood.Msg:
		if m.Kind == ackflood.Flood {
			m.Value = l.Value
			a = a.WithPayload(m)
		}
	case bracha.Msg:
		m.Value = l.Value
		a = a.WithPayload(m)
	}
	return []core.Action{a}
}

// campaign is the campaign of lesson 11 with validity as its only measure,
// and the replications of lesson 12.
func campaign() experiment.Campaign {
	return experiment.Campaign{
		Name: "lesson13",
		Seed: 1,
		Parameters: []experiment.Parameter{
			experiment.Strings("algorithm", "naive", "reliable", "bracha"),
			experiment.Strings("failure", "crash", "liar"),
			experiment.Ints("n", 10),
			experiment.Range("f", 0, 5),
		},
		Build:        run,
		Measures:     []experiment.Measure{metrics.Validity("hello")},
		Replications: experiment.Replications{Min: 100, Max: 1000, HalfWidth: 0.05},
	}
}

// grid prints one number of validity for every scenario: one row for each
// algorithm and failure, one column for each f.
func grid(res *experiment.Results, number func(experiment.Stat) float64) {
	fmt.Printf("%-18s", "")
	for f := 0; f <= 5; f++ {
		fmt.Printf("%6s", fmt.Sprintf("f=%d", f))
	}
	fmt.Println()
	for _, a := range []string{"naive", "reliable", "bracha"} {
		for _, fl := range []string{"crash", "liar"} {
			fmt.Printf("%-18s", a+", "+fl)
			for f := 0; f <= 5; f++ {
				c := res.Cell(experiment.Scenario{"algorithm": a, "failure": fl, "n": 10, "f": f})
				fmt.Printf("  %.2f", number(c.Stats["validity"]))
			}
			fmt.Println()
		}
	}
}

func main() {
	c := campaign()
	res, err := c.Run(experiment.Options{Out: "results/lesson13"})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Println("## Fraction of the runs where validity held")
	grid(res, func(st experiment.Stat) float64 { return st.Prop.P })
	fmt.Println("\n## Lower end of its interval")
	grid(res, func(st experiment.Stat) float64 { return st.Prop.Lo })
}
