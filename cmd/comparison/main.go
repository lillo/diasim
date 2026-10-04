package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"runtime"
	"strconv"

	"diasim/examples/bully"
	"diasim/examples/raft"
	"diasim/examples/raft_robust"
	"diasim/internal/thesis"
	"diasim/pkg/core"
)

// ── Result ───────────────────────────────────────────────────────────────────

type result struct {
	algorithm       string
	failureType     string
	n, f            int
	seed            int64
	leaderElected   bool
	leaderCorrect   bool
	leaderAgreement float64
	valuesCommitted float64
	valuesCorrect   float64
	steps           int
	terminated      bool
}

// ── Analysis helpers ─────────────────────────────────────────────────────────

func analyzeRaft(sim *core.Simulator, ids []core.NodeID, values []any) result {
	var r result
	leader := raft.LeaderID(sim, ids)
	r.leaderElected = leader != ""
	if leader != "" {
		r.leaderCorrect = !sim.IsByzantine(leader)
	}
	leaderVotes := make(map[core.NodeID]int)
	correctCount := 0
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		correctCount++
		if lid := raft.CurrentLeader(sim, id); lid != "" {
			leaderVotes[lid]++
		}
	}
	maxVotes := 0
	for _, c := range leaderVotes {
		if c > maxVotes {
			maxVotes = c
		}
	}
	if correctCount > 0 {
		r.leaderAgreement = float64(maxVotes) / float64(correctCount)
	}
	committed, correct := 0, 0
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		cv := raft.Committed(sim, id)
		if len(cv) >= len(values) {
			committed++
			match := true
			for i, v := range values {
				if i < len(cv) && cv[i] != v {
					match = false
					break
				}
			}
			if match {
				correct++
			}
		}
	}
	if correctCount > 0 {
		r.valuesCommitted = float64(committed) / float64(correctCount)
		r.valuesCorrect = float64(correct) / float64(correctCount)
	}
	return r
}

func analyzeRaftRobust(sim *core.Simulator, ids []core.NodeID, values []any) result {
	var r result
	leader := raft_robust.LeaderID(sim, ids)
	r.leaderElected = leader != ""
	if leader != "" {
		r.leaderCorrect = !sim.IsByzantine(leader)
	}
	leaderVotes := make(map[core.NodeID]int)
	correctCount := 0
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		correctCount++
		if lid := raft_robust.CurrentLeader(sim, id); lid != "" {
			leaderVotes[lid]++
		}
	}
	maxVotes := 0
	for _, c := range leaderVotes {
		if c > maxVotes {
			maxVotes = c
		}
	}
	if correctCount > 0 {
		r.leaderAgreement = float64(maxVotes) / float64(correctCount)
	}
	committed, correct := 0, 0
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		cv := raft_robust.Committed(sim, id)
		if len(cv) >= len(values) {
			committed++
			match := true
			for i, v := range values {
				if i < len(cv) && cv[i] != v {
					match = false
					break
				}
			}
			if match {
				correct++
			}
		}
	}
	if correctCount > 0 {
		r.valuesCommitted = float64(committed) / float64(correctCount)
		r.valuesCorrect = float64(correct) / float64(correctCount)
	}
	return r
}

func analyzeBully(sim *core.Simulator, ids []core.NodeID, values []any) result {
	var r result
	leader := bully.LeaderID(sim, ids)
	r.leaderElected = leader != ""
	if leader != "" {
		r.leaderCorrect = !sim.IsByzantine(leader)
	}
	agreedLeader, count, total := bully.AgreedLeader(sim, ids)
	_ = agreedLeader
	if total > 0 {
		r.leaderAgreement = float64(count) / float64(total)
	}
	committed, correct := 0, 0
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		cv := bully.Committed(sim, id)
		if len(cv) >= len(values) {
			committed++
			have := make(map[string]bool)
			for _, v := range cv {
				have[fmt.Sprintf("%v", v)] = true
			}
			allPresent := true
			for _, v := range values {
				if !have[fmt.Sprintf("%v", v)] {
					allPresent = false
					break
				}
			}
			if allPresent {
				correct++
			}
		}
	}
	if total > 0 {
		r.valuesCommitted = float64(committed) / float64(total)
		r.valuesCorrect = float64(correct) / float64(total)
	}
	return r
}

// ── Main ─────────────────────────────────────────────────────────────────────

func main() {
	n := thesis.N
	ids := thesis.IDs()
	algos := thesis.ElectionAlgorithms

	outFile, err := os.Create("comparison_results.csv")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	defer outFile.Close()

	w := csv.NewWriter(outFile)
	defer w.Flush()

	w.Write([]string{
		"algorithm", "failure_type", "n", "f", "seed", "repetition",
		"leader_elected", "leader_correct", "leader_agreement",
		"values_committed", "values_correct",
		"steps", "terminated",
	})

	fmt.Printf("DIASIM Comparison — n=%d, f=0..%d, %d CPUs, %d reps\n",
		n, thesis.MaxF, runtime.NumCPU(), len(thesis.Seeds))
	fmt.Printf("Algorithms: %v | MaxSteps: %d\n\n", algos, thesis.ElectionMaxSteps)

	descriptions := map[string]string{
		"crash_permanent": "f nodes crash permanently at t=1",
		"byz_active":      "f Byzantine followers forge-and-flood",
		"byz_leader":      "highest-priority node is Byzantine + f-1 followers",
	}
	analyzers := map[string]func(*core.Simulator, []core.NodeID, []any) result{
		"bully":       analyzeBully,
		"raft":        analyzeRaft,
		"raft_robust": analyzeRaftRobust,
	}

	total := len(thesis.ElectionFailures) * len(algos) * (thesis.MaxF + 1) * len(thesis.Seeds)
	done := 0

	for _, failure := range thesis.ElectionFailures {
		fmt.Printf("═══ %s ═══\n%s\n\n", failure, descriptions[failure])

		for f := 0; f <= thesis.MaxF; f++ {
			for _, algo := range algos {
				for rep, seed := range thesis.Seeds {
					cfg := thesis.ElectionConfig(algo, failure, f, seed)
					cfg.DiscardTrace = true
					sim := core.New(cfg)
					steps := sim.Run()
					r := analyzers[algo](sim, ids, thesis.Values)
					r.steps = steps
					r.terminated = steps < cfg.MaxSteps
					r.algorithm = algo
					r.failureType = failure
					r.n = n
					r.f = f
					r.seed = seed

					le := strconv.FormatBool(r.leaderElected)
					lc := strconv.FormatBool(r.leaderCorrect)
					te := strconv.FormatBool(r.terminated)

					w.Write([]string{
						r.algorithm, r.failureType,
						strconv.Itoa(r.n), strconv.Itoa(r.f),
						strconv.FormatInt(r.seed, 10), strconv.Itoa(rep),
						le, lc,
						fmt.Sprintf("%.4f", r.leaderAgreement),
						fmt.Sprintf("%.4f", r.valuesCommitted),
						fmt.Sprintf("%.4f", r.valuesCorrect),
						strconv.Itoa(r.steps), te,
					})

					done++
					pct := float64(done) / float64(total) * 100
					t := "✓"
					if !r.terminated {
						t = "✗"
					}
					fmt.Printf("\r  [%5.1f%%] %-12s f=%-2d %-15s rep=%d  ldr=%v(%v) agr=%.2f val=%.2f %s",
						pct, algo, f, failure, rep,
						r.leaderElected, r.leaderCorrect,
						r.leaderAgreement, r.valuesCorrect, t)
				}
				fmt.Println()
			}
		}
		fmt.Println()
	}

	fmt.Printf("Results written to comparison_results.csv\n")
}
