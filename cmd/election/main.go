// Command election runs the reference election campaign: Bully, Raft and
// Raft with Pre-Vote and CheckQuorum under crashes and Byzantine faults
// (see internal/campaigns).
//
//	go run ./cmd/election          # quick: n = 31, ten seeds -> results/election-quick/
//	go run ./cmd/election -full    # full: n in {7, 13, 31, 61} -> results/election/
//	go run ./cmd/election -h       # the other flags
package main

import "github.com/lillo/diasim/internal/campaigns"

func main() { campaigns.Main(campaigns.ElectionCampaign) }
