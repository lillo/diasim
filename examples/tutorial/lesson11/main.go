// Lesson 11 of the tutorial (docs/tutorial/11-a-campaign.md): a campaign
// that measures naive flooding, reliable flooding and Bracha under crashes
// and liars.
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

// run is the run of a scenario, built like the configuration of lesson 3
// with the values of the parameters read from the scenario, delays up to 10
// and a horizon. The initiator is N0, the
// value "hello"; Bracha is configured for F = (n-1)/3. The faulty nodes are
// the last f, never N0.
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

// campaign is the declaration of the campaign.
func campaign() experiment.Campaign {
	return experiment.Campaign{
		Name: "lesson11",
		Seed: 1,
		Parameters: []experiment.Parameter{
			experiment.Strings("algorithm", "naive", "reliable", "bracha"),
			experiment.Strings("failure", "crash", "liar"),
			experiment.Ints("n", 10),
			experiment.Range("f", 0, 5),
		},
		Build: run,
		Measures: []experiment.Measure{
			metrics.Validity("hello"),
			metrics.AgreementOf(),
			metrics.Latency(0.95),
			experiment.Messages(),
			experiment.Terminated(),
		},
		Replications: experiment.Replications{Min: 100},
	}
}

func main() {
	c := campaign()
	res, err := c.Run(experiment.Options{Out: "results/lesson11", Progress: os.Stderr})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	res.Print(os.Stdout)

	// Reopen the first run of naive flooding with one liar where validity
	// failed, with its trace.
	for _, r := range res.Runs {
		if r.Scenario.String("algorithm") == "naive" && r.Scenario.String("failure") == "liar" &&
			r.Scenario.Int("f") == 1 && r.Obs["validity"].Value == 0 {
			sim := c.One(r.Scenario, r.Replica)
			fmt.Printf("\nnaive, liar, f=1, replica %d: %v\n", r.Replica, core.ByName(sim, outputs.Deliver.Last(sim)))
			break
		}
	}
}
