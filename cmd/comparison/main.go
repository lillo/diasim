// Command comparison runs the comparison campaign of the thesis (Bully,
// Raft and Raft_Robust under crashes and Byzantine faults). Without flags
// it reproduces the thesis CSV; with -full it runs the D0 campaign, which
// adds the paired comparison of Raft_Robust and Raft.
//
//	go run .            # in cmd/comparison: writes comparison_results.csv
//	go run . -full      # writes results/comparison/
package main

import (
	"diasim/internal/thesis"
	"diasim/pkg/experiment"
)

func main() {
	thesis.Main(func(m thesis.Mode) experiment.Campaign {
		return thesis.ElectionCampaign("comparison", thesis.ElectionAlgorithms, m)
	}, thesis.WriteElectionCSV, "comparison_results.csv")
}
