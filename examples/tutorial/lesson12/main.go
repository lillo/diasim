// Lesson 12 of the tutorial (docs/tutorial/12-how-sure-are-we.md): how
// precise the fraction of a campaign is, and how many runs it needs.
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

// campaign is a campaign of lesson 11 with liars only, and validity as its
// only measure: one algorithm, the values f of the number of liars, and
// the replications.
func campaign(algorithm string, f experiment.Parameter, reps experiment.Replications) experiment.Campaign {
	return experiment.Campaign{
		Name: "lesson12",
		Seed: 1,
		Parameters: []experiment.Parameter{
			experiment.Strings("algorithm", algorithm),
			experiment.Strings("failure", "liar"),
			experiment.Ints("n", 10),
			f,
		},
		Build:        run,
		Measures:     []experiment.Measure{metrics.Validity("hello")},
		Replications: reps,
	}
}

// validity runs a campaign with a single scenario and returns the
// statistic of validity.
func validity(algorithm string, f int, runs int) experiment.Stat {
	c := campaign(algorithm, experiment.Ints("f", f), experiment.Replications{Min: runs})
	res, err := c.Run(experiment.Options{})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	return res.Cells[0].Stats["validity"]
}

// show prints the statistic of validity on one line.
func show(st experiment.Stat) {
	p := st.Prop
	fmt.Printf("%5d runs: validity held in %4d, fraction %.2f, interval [%.2f, %.2f]\n",
		p.N, p.Successes, p.P, p.Lo, p.Hi)
}

func main() {
	fmt.Println("## Naive flooding, one liar")
	for _, runs := range []int{10, 100, 1000} {
		show(validity("naive", 1, runs))
	}

	fmt.Println("\n## Bracha, three liars")
	show(validity("bracha", 3, 100))

	fmt.Println("\n## Naive flooding, 0 to 5 liars, runs where they are needed")
	c := campaign("naive", experiment.Range("f", 0, 5),
		experiment.Replications{Min: 100, Max: 1000, HalfWidth: 0.05})
	res, err := c.Run(experiment.Options{})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	res.Print(os.Stdout)
}
