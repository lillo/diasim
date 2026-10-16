package experiment

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"sync"

	"diasim/pkg/core"
	"diasim/pkg/stats"
	"diasim/pkg/trace"
)

// Options control the execution of a campaign.
type Options struct {
	// Out is the directory of the results (runs.jsonl, summary.csv,
	// summary.md, campaign.json); "" writes nothing.
	Out string
	// Workers run in parallel (default: every core).
	Workers int
	// Progress, if set, receives a progress line ("round r, k/total
	// runs") as the runs of each round are dispatched, and the total at
	// the end.
	Progress io.Writer
}

// RunRecord is the record of one run.
type RunRecord struct {
	Scenario    Scenario       `json:"scenario"`             // the scenario
	Replica     int            `json:"replica"`              // the index of the replica of the scenario
	Seed        int64          `json:"seed"`                 // the seed of the run
	Replication int            `json:"replication"`          // the replication of the run
	Steps       int            `json:"steps"`                // events processed
	End         int64          `json:"end"`                  // time of the last event
	EndReason   string         `json:"end_reason,omitempty"` // see core.Simulator.EndReason
	Obs         map[string]Obs `json:"measures"`             // the observation of each measure, by name

	index int // of the scenario in the design
}

// One runs a single replica of a scenario and returns the finished simulator,
// with its trace in memory: the same run the campaign ran, to debug it.
func (c *Campaign) One(p Scenario, replica int) *core.Simulator {
	cfg := c.config(p, replica)
	if cfg.LogOutput == nil {
		cfg.LogOutput = io.Discard
	}
	sim := core.New(cfg)
	sim.Run()
	return sim
}

// execute runs one replica of a scenario and measures it.
func (c *Campaign) execute(idx int, p Scenario, replica int) RunRecord {
	cfg := c.config(p, replica)
	counts := trace.Counter{}
	cfg.LogOutput = io.Discard
	cfg.DiscardTrace = true
	cfg.Trace = append(append([]core.Sink(nil), cfg.Trace...), counts)
	sim := core.New(cfg)
	steps := sim.Run()
	r := Run{Scenario: p, Replica: replica, Seed: cfg.Seed, Replication: cfg.Replication, Config: cfg,
		Sim: sim, Nodes: cfg.Nodes, Steps: steps, End: sim.Time(), EndReason: sim.EndReason(), Counts: counts}
	rec := RunRecord{Scenario: p, Replica: replica, Seed: cfg.Seed, Replication: cfg.Replication,
		Steps: steps, End: r.End, EndReason: r.EndReason, Obs: map[string]Obs{}, index: idx}
	for _, m := range c.Measures {
		rec.Obs[m.Name] = m.Eval(r)
	}
	return rec
}

// Run executes the campaign: every scenario with its
// replications, in parallel on opt.Workers, then the aggregates and the
// analyses; with opt.Out it writes the results there. It returns an error,
// without running anything, if a run of the campaign has no horizon
// (SimConfig.MaxTime) or has no Build.
func (c *Campaign) Run(opt Options) (*Results, error) {
	workers := opt.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	if c.Build == nil {
		return nil, fmt.Errorf("experiment: campaign %s has no Build", c.Name)
	}
	pts := c.scenarios()
	for _, p := range pts {
		if cfg := c.config(p, 0); cfg.MaxTime <= 0 {
			return nil, fmt.Errorf("experiment: campaign %s, scenario %v: every run of a campaign needs a horizon: set SimConfig.MaxTime in Build", c.Name, p)
		}
	}
	rep := c.Replications
	first := rep.Min
	if len(rep.Seeds) > 0 {
		first = len(rep.Seeds)
	}
	if first <= 0 {
		first = 10
	}
	done := make([]int, len(pts)) // replicas run per scenario
	var runs []RunRecord

	type task struct{ idx, replica int }
	for round := 0; ; round++ {
		var tasks []task
		from := make([]int, len(pts))
		for i := range pts {
			from[i] = done[i]
			want := first
			if round > 0 {
				if len(rep.Seeds) > 0 || rep.HalfWidth <= 0 || done[i] >= rep.Max || !c.needMore(runs, i) {
					continue
				}
				want = done[i] + first
				if want > rep.Max {
					want = rep.Max
				}
			}
			done[i] = want
		}
		// Replica-major order: the runs of the expensive scenarios are spread
		// over the round instead of all coming last (the results do not
		// depend on the order).
		for r := 0; ; r++ {
			added := false
			for i := range pts {
				if from[i]+r < done[i] {
					tasks = append(tasks, task{i, from[i] + r})
					added = true
				}
			}
			if !added {
				break
			}
		}
		if len(tasks) == 0 {
			break
		}
		out := make([]RunRecord, len(tasks))
		var wg sync.WaitGroup
		next := make(chan int)
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for k := range next {
					out[k] = c.execute(tasks[k].idx, pts[tasks[k].idx], tasks[k].replica)
				}
			}()
		}
		for k := range tasks {
			next <- k
			if opt.Progress != nil && (k+1)%max(1, len(tasks)/100) == 0 {
				fmt.Fprintf(opt.Progress, "\r  %s: round %d, %d/%d runs", c.Name, round+1, k+1, len(tasks))
			}
		}
		close(next)
		wg.Wait()
		runs = append(runs, out...)
	}
	if opt.Progress != nil {
		fmt.Fprintf(opt.Progress, "\r  %s: %d runs\n", c.Name, len(runs))
	}
	sort.SliceStable(runs, func(i, j int) bool {
		if runs[i].index != runs[j].index {
			return runs[i].index < runs[j].index
		}
		return runs[i].Replica < runs[j].Replica
	})
	res := newResults(c, pts, runs)
	if opt.Out != "" {
		if err := os.MkdirAll(opt.Out, 0o755); err != nil {
			return res, err
		}
		if err := res.writeAll(opt.Out); err != nil {
			return res, err
		}
	}
	return res, nil
}

// needMore reports whether some proportion of scenario i is still too uncertain.
func (c *Campaign) needMore(runs []RunRecord, i int) bool {
	for _, m := range c.Measures {
		if m.Kind != Proportion {
			continue
		}
		s, n := 0, 0
		for _, r := range runs {
			if r.index == i && !r.Obs[m.Name].Missing {
				n++
				if r.Obs[m.Name].Value == 1 {
					s++
				}
			}
		}
		if n > 0 && stats.NeedMore(s, n, c.Replications.confidence(), c.Replications.HalfWidth) {
			return true
		}
	}
	return false
}

// Reanalyze recomputes the aggregates and the analyses of a campaign from
// the runs it wrote to dir (runs.jsonl), without running them again, and
// rewrites summary.csv and summary.md. c must be the declaration that ran
// the campaign — the same parameters and measures — but its analyses may
// differ: this is how an analysis is added or changed after the fact.
// runs.jsonl and campaign.json are left as they are.
func (c *Campaign) Reanalyze(dir string) (*Results, error) {
	f, err := os.Open(dir + "/runs.jsonl")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	pts := c.scenarios()
	order := c.parameterNames()
	index := map[string]int{}
	for i, p := range pts {
		index[p.format(order)] = i
	}
	var runs []RunRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for line := 1; sc.Scan(); line++ {
		var r RunRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("%s/runs.jsonl:%d: %v", dir, line, err)
		}
		i, ok := index[r.Scenario.format(order)]
		if !ok {
			return nil, fmt.Errorf("%s/runs.jsonl:%d: scenario %v is not in the design of campaign %s", dir, line, r.Scenario, c.Name)
		}
		for _, m := range c.Measures {
			if _, ok := r.Obs[m.Name]; !ok {
				return nil, fmt.Errorf("%s/runs.jsonl:%d: no measure %q: not the runs of this campaign", dir, line, m.Name)
			}
		}
		r.Scenario, r.index = pts[i], i // the values with their declared types
		runs = append(runs, r)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	res := newResults(c, pts, runs)
	for name, write := range map[string]func(io.Writer) error{
		"summary.csv": res.WriteSummaryCSV,
		"summary.md":  res.WriteSummary,
	} {
		out, err := os.Create(dir + "/" + name)
		if err != nil {
			return res, err
		}
		err = write(out)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return res, err
		}
	}
	return res, nil
}
