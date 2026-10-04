package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"runtime"
	"strconv"

	"diasim/examples/bracha"
	"diasim/examples/flooding"
	"diasim/examples/flooding_naive"
	"diasim/internal/thesis"
	"diasim/pkg/core"
)

// ── Result ───────────────────────────────────────────────────────────────────

type result struct {
	algorithm    string
	failureType  string
	n, f         int
	seed         int64
	delivered    int // correct nodes that got the CORRECT value
	totalCorrect int
	agreed       int // nodes in the majority group
	anyDelivered int // correct nodes that got ANY value
	steps        int
	terminated   bool // false if simulation was cut off by MaxSteps
}

func (r result) deliveryRate() float64 {
	if r.totalCorrect == 0 {
		return 0
	}
	return float64(r.delivered) / float64(r.totalCorrect)
}

func (r result) agreementRate() float64 {
	if r.anyDelivered == 0 {
		return 1.0
	}
	return float64(r.agreed) / float64(r.anyDelivered)
}

// ── Generic analysis ─────────────────────────────────────────────────────────

// analyze evaluates a broadcast run; value returns the value a node delivered.
func analyze(sim *core.Simulator, ids []core.NodeID, value func(*core.Simulator, core.NodeID) (any, bool), correctValue any) result {
	var r result
	values := make(map[string]int)
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		r.totalCorrect++
		v, ok := value(sim, id)
		if ok {
			r.anyDelivered++
			key := fmt.Sprintf("%v", v)
			values[key]++
			if v == correctValue {
				r.delivered++
			}
		}
	}
	for _, c := range values {
		if c > r.agreed {
			r.agreed = c
		}
	}
	return r
}

// ── Main ─────────────────────────────────────────────────────────────────────

func main() {
	n := thesis.N
	ids := thesis.IDs()

	outFile, err := os.Create("cmd/robustness/robustness_results.csv")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	defer outFile.Close()

	w := csv.NewWriter(outFile)
	defer w.Flush()

	w.Write([]string{
		"algorithm", "failure_type", "n", "f", "seed", "repetition",
		"delivered_correct", "any_delivered", "total_correct",
		"delivery_rate", "agreed", "agreement_rate",
		"steps", "terminated",
	})

	fmt.Printf("DIASIM Robustness — n=%d, brachaF=%d, testF=0..%d, %d CPUs, %d reps\n",
		n, thesis.BrachaF, thesis.MaxF, runtime.NumCPU(), len(thesis.Seeds))
	fmt.Printf("Delay: SeededDelay{1, 10}, MaxSteps for ACK: %d\n\n", thesis.MaxStepsForACK)

	descriptions := map[string]string{
		"crash_temporary": "f nodes crash at t=1, recover at t=15",
		"crash_permanent": "f nodes crash permanently at t=1",
		"byz_active":      "f Byzantine followers forge-and-flood fake values",
		"byz_broadcaster": "Byzantine broadcaster equivocates + f-1 followers amplify",
	}
	value := map[string]func(*core.Simulator, core.NodeID) (any, bool){
		"flooding_naive": flooding_naive.ReceivedValue,
		"flooding_ack":   flooding.ReceivedValue,
		"bracha":         bracha.DeliveredValue,
	}

	total := len(thesis.BroadcastFailures) * len(thesis.BroadcastAlgorithms) * (thesis.MaxF + 1) * len(thesis.Seeds)
	done := 0

	for _, failure := range thesis.BroadcastFailures {
		fmt.Printf("═══ %s ═══\n%s\n\n", failure, descriptions[failure])

		for f := 0; f <= thesis.MaxF; f++ {
			for _, algo := range thesis.BroadcastAlgorithms {
				for rep, seed := range thesis.Seeds {
					cfg := thesis.BroadcastConfig(algo, failure, f, seed)
					cfg.DiscardTrace = true
					sim := core.New(cfg)
					steps := sim.Run()
					r := analyze(sim, ids, value[algo], thesis.CorrectValue)
					r.steps = steps
					r.terminated = cfg.MaxSteps == 0 || steps < cfg.MaxSteps
					r.algorithm = algo
					r.failureType = failure
					r.n = n
					r.f = f
					r.seed = seed

					termStr := "true"
					if !r.terminated {
						termStr = "false"
					}

					w.Write([]string{
						r.algorithm, r.failureType,
						strconv.Itoa(r.n), strconv.Itoa(r.f),
						strconv.FormatInt(r.seed, 10), strconv.Itoa(rep),
						strconv.Itoa(r.delivered), strconv.Itoa(r.anyDelivered),
						strconv.Itoa(r.totalCorrect),
						fmt.Sprintf("%.4f", r.deliveryRate()),
						strconv.Itoa(r.agreed),
						fmt.Sprintf("%.4f", r.agreementRate()),
						strconv.Itoa(r.steps), termStr,
					})

					done++
					pct := float64(done) / float64(total) * 100
					t := "✓"
					if !r.terminated {
						t = "✗"
					}
					fmt.Printf("\r  [%5.1f%%] %-15s f=%-2d %-18s rep=%d  del=%.2f agr=%.2f %s (%d/%d/%d)",
						pct, algo, f, failure, rep,
						r.deliveryRate(), r.agreementRate(), t,
						r.delivered, r.anyDelivered, r.totalCorrect)
				}
				fmt.Println()
			}
		}
		fmt.Println()
	}

	fmt.Printf("Results written to robustness_results.csv\n")
}
