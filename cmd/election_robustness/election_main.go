// Command election_robustness runs the election campaign of the thesis
// (Bully and Raft under crashes and Byzantine faults). Without flags it
// reproduces the thesis CSV; with -full it runs the D0 campaign.
//
//	go run .            # in cmd/election_robustness: writes election_results.csv
//	go run . -full      # writes results/election-robustness/
package main

import (
	"diasim/internal/thesis"
	"diasim/pkg/experiment"
)

func main() {
	thesis.Main(func(m thesis.Mode) experiment.Campaign {
		return thesis.ElectionCampaign("election-robustness", thesis.ElectionAlgorithms[:2], m)
	}, thesis.WriteElectionCSV, "election_results.csv")
}
