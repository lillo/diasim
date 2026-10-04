// Command robustness runs the broadcast robustness campaign of the thesis
// (naive flooding, flooding with ACK, Bracha under crashes and Byzantine
// faults). Without flags it reproduces the thesis CSV; with -full it runs
// the D0 campaign (see internal/thesis and package experiment).
//
//	go run ./cmd/robustness           # writes cmd/robustness/robustness_results.csv
//	go run ./cmd/robustness -full     # writes results/broadcast-robustness/
package main

import "diasim/internal/thesis"

func main() {
	thesis.Main(thesis.BroadcastCampaign, thesis.WriteBroadcastCSV, "cmd/robustness/robustness_results.csv")
}
