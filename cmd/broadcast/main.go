// Command broadcast runs the reference broadcast campaign: naive flooding,
// flooding with ACK and Bracha under crashes and Byzantine faults (see
// internal/campaigns).
//
//	go run ./cmd/broadcast          # quick: n = 31, ten seeds -> results/broadcast-quick/
//	go run ./cmd/broadcast -full    # full: n in {7, 13, 31, 61} -> results/broadcast/
//	go run ./cmd/broadcast -h       # the other flags
package main

import "github.com/lillo/diasim/internal/campaigns"

func main() { campaigns.Main(campaigns.BroadcastCampaign) }
