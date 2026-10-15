// Lesson 12 of the tutorial (docs/tutorial/12-reading-the-results.md): the
// campaign of lesson 11 with a safety measure, sequential stopping, and the
// analyses that read it: thresholds and coverage.
package main

import (
	"fmt"
	"math/rand"
	"os"

	"diasim/examples/broadcast/ackflood"
	"diasim/examples/broadcast/bracha"
	"diasim/examples/broadcast/naiveflood"
	"diasim/pkg/adversary"
	"diasim/pkg/core"
	"diasim/pkg/experiment"
	"diasim/pkg/faults"
	"diasim/pkg/metrics"
)

// The three algorithms of the tutorial, in their reference version
// (examples/broadcast). The initiator is N0, the value "hello"; Bracha is
// configured for F = (n-1)/3.
var algorithm = experiment.Algorithms("algorithm",
	experiment.Option("naive", func(s experiment.Scenario) core.Algorithm {
		return &naiveflood.Algorithm{Initiator: "N0", Value: "hello"}
	}),
	experiment.Option("reliable", func(s experiment.Scenario) core.Algorithm {
		return &ackflood.Algorithm{Initiator: "N0", Value: "hello"}
	}),
	experiment.Option("bracha", func(s experiment.Scenario) core.Algorithm {
		return &bracha.Algorithm{Broadcaster: "N0", Value: "hello", F: (s.Int("n") - 1) / 3}
	}),
)

// The two failures: the last f nodes crash permanently at t=1, or they are
// liars (they never include N0, the initiator).
var failure = experiment.Faultloads("failure",
	experiment.Option("crash", func(s experiment.Scenario, net faults.Net) faults.Faultload {
		return faults.Crash(net.Last(s.Int("f")), 1)
	}),
	experiment.Option("liar", func(s experiment.Scenario, net faults.Net) faults.Faultload {
		return faults.Byzantine(net.Last(s.Int("f")), adversary.Intercept(liar{Value: "evil"}))
	}),
)

// liar is the liar of lesson 8, for the messages of the three algorithms:
// every value its node sends becomes Value.
type liar struct{ Value any }

func (l liar) InterceptSend(_ core.NodeID, a core.Action, _ []core.NodeID, _ *rand.Rand) []core.Action {
	switch m := a.Payload.(type) {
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
		Name: "lesson12",
		Seed: 1,
		Parameters: []experiment.Parameter{
			algorithm,
			failure,
			experiment.Ints("n", 10),
			experiment.Range("f", 0, 5),
		},
		Network:   experiment.Network{Size: "n"}, // a full mesh of n nodes
		Algorithm: algorithm,
		Faults:    failure,
		Sim: experiment.Sim{
			Delay:   func() core.DelayModel { return &core.SeededDelay{Min: 1, Max: 10} },
			MaxTime: 300,
		},
		Measures: []experiment.Measure{
			metrics.Validity("hello"),
			metrics.AgreementOf(),
			metrics.Latency(0.95),
			experiment.Messages(),
			experiment.Terminated(),
			metrics.BroadcastSafe("N0", "hello"),
		},
		Replications: experiment.Replications{Min: 100, Max: 1000, HalfWidth: 0.05},
		Analyses: []experiment.Analysis{
			experiment.Threshold{Measure: "validity", Over: "f", Level: 0.5, Theory: brachaF},
			experiment.Coverage{Measure: "agreement", Over: "f"},
		},
	}
}

// brachaF is the theoretical threshold of validity: Bracha's F, (n-1)/3;
// none (-1) for the two floodings.
func brachaF(s experiment.Scenario) int {
	if s.String("algorithm") == "bracha" {
		return (s.Int("n") - 1) / 3
	}
	return -1
}

// findings prints the findings of the analyses.
func findings(res *experiment.Results) {
	for _, f := range res.Findings {
		fmt.Printf("%s, %s: %s\n", f.Analysis, f.Group, f.Text)
	}
}

func main() {
	c := campaign()
	res, err := c.Run(experiment.Options{Out: "results/lesson12"})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	res.Print(os.Stdout)

	// Two more analyses, on the same runs: nothing is run again.
	c.Analyses = append(c.Analyses,
		experiment.Threshold{Measure: "validity", Over: "f", Theory: brachaF},
		experiment.Coverage{Measure: "safe", Over: "f"},
	)
	res, err = c.Reanalyze("results/lesson12")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("\n## After Reanalyze")
	findings(res)
}
