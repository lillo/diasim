// Lesson 14 of the tutorial (docs/tutorial/14-a-number-that-lies.md):
// Bracha beyond its threshold, where agreement holds and means nothing.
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
	"github.com/lillo/diasim/pkg/outputs"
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

// campaign is Bracha from f = 3 to 5, under crashes and liars, with a
// safety measure next to validity and agreement.
func campaign() experiment.Campaign {
	return experiment.Campaign{
		Name: "lesson14",
		Seed: 1,
		Parameters: []experiment.Parameter{
			experiment.Strings("algorithm", "bracha"),
			experiment.Strings("failure", "crash", "liar"),
			experiment.Ints("n", 10),
			experiment.Range("f", 3, 5),
		},
		Build: run,
		Measures: []experiment.Measure{
			metrics.Validity("hello"),
			metrics.AgreementOf(),
			metrics.BroadcastSafe("N0", "hello"),
		},
		Replications: experiment.Replications{Min: 100},
	}
}

func main() {
	c := campaign()
	res, err := c.Run(experiment.Options{})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	res.Print(os.Stdout)

	// Reopen the first run of three scenarios, and show what the correct
	// nodes delivered.
	fmt.Println("\n## What the correct nodes delivered, in the first run")
	for _, s := range []experiment.Scenario{
		{"algorithm": "bracha", "failure": "crash", "n": 10, "f": 4},
		{"algorithm": "bracha", "failure": "liar", "n": 10, "f": 4},
		{"algorithm": "bracha", "failure": "liar", "n": 10, "f": 5},
	} {
		sim := c.One(s, 0)
		delivered := outputs.Deliver.Last(sim)
		fmt.Printf("%s, f=%d:", s.String("failure"), s.Int("f"))
		for _, id := range sim.Nodes().All() {
			if !sim.IsCorrect(id) {
				continue
			}
			v, ok := delivered[id]
			if !ok {
				v = "-"
			}
			fmt.Printf(" %s:%v", sim.Name(id), v)
		}
		fmt.Println()
	}
}
