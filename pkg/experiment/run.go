package experiment

import (
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"sort"
	"sync"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/stats"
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

	index int   // of the scenario in the design
	err   error // why the run could not be measured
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

// execute runs one replica of a scenario and measures it. A panic in Build,
// in the run or in a measure, and an observation that is not a number,
// become the record's error.
func (c *Campaign) execute(idx int, p Scenario, replica int) (rec RunRecord) {
	defer func() {
		if x := recover(); x != nil {
			rec = RunRecord{Scenario: p, Replica: replica, index: idx,
				err: fmt.Errorf("scenario %v, replica %d: panic: %v", p, replica, x)}
		}
	}()
	cfg := c.config(p, replica)
	cfg.LogOutput = io.Discard
	cfg.DiscardTrace = true
	sim := core.New(cfg)
	steps := sim.Run()
	r := Run{Scenario: p, Replica: replica, Seed: cfg.Seed, Replication: cfg.Replication, Config: cfg,
		Sim: sim, Nodes: cfg.Nodes.All(), Steps: steps, End: sim.Time(), EndReason: sim.EndReason()}
	rec = RunRecord{Scenario: p, Replica: replica, Seed: cfg.Seed, Replication: cfg.Replication,
		Steps: steps, End: r.End, EndReason: r.EndReason, Obs: map[string]Obs{}, index: idx}
	for _, m := range c.Measures {
		o := m.Eval(r)
		if math.IsNaN(o.Value) || math.IsInf(o.Value, 0) {
			rec.err = fmt.Errorf("scenario %v, replica %d: measure %q observed %v", p, replica, m.Name, o.Value)
		}
		rec.Obs[m.Name] = o
	}
	return rec
}

// Run executes the campaign: every scenario with its replications, in
// parallel on opt.Workers, then the aggregates; with opt.Out it writes the
// results there. It returns an error, without running anything, if the
// campaign has no Build, if two of its measures, or a measure and a
// parameter, have the same name (the second would overwrite the first in
// the results: rename one by setting Measure.Name), if the configuration of
// a scenario is invalid (core.SimConfig.Validate), or if a run has no
// horizon (SimConfig.MaxTime).
func (c *Campaign) Run(opt Options) (*Results, error) {
	workers := opt.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	if c.Build == nil {
		return nil, fmt.Errorf("experiment: campaign %s has no Build", c.Name)
	}
	names := map[string]string{}
	for _, p := range c.Parameters {
		if _, ok := names[p.ParameterName()]; ok {
			return nil, fmt.Errorf("experiment: campaign %s: two parameters are named %q", c.Name, p.ParameterName())
		}
		names[p.ParameterName()] = "a parameter"
	}
	if err := c.Replications.check(); err != nil {
		return nil, fmt.Errorf("experiment: campaign %s: %w", c.Name, err)
	}
	for _, m := range c.Measures {
		if m.Kind < Proportion || m.Kind > Time || m.Eval == nil {
			return nil, fmt.Errorf("experiment: campaign %s: measure %q needs a Kind and an Eval (use ProportionOf, ValueOf, CountOf or TimeOf)", c.Name, m.Name)
		}
		if what, ok := names[m.Name]; ok {
			return nil, fmt.Errorf("experiment: campaign %s: measure %q has the name of %s; rename it by setting its Name", c.Name, m.Name, what)
		}
		names[m.Name] = "another measure"
	}
	pts := c.scenarios()
	if len(pts) == 0 {
		return nil, fmt.Errorf("experiment: campaign %s has no scenario (a parameter without values, or Skip excludes them all)", c.Name)
	}
	for _, p := range pts {
		cfg := c.config(p, 0)
		if err := cfg.Validate(); err != nil {
			return nil, fmt.Errorf("experiment: campaign %s, scenario %v: %w", c.Name, p, err)
		}
		if cfg.MaxTime <= 0 {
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
		for _, r := range out { // the first failure, in the order of the tasks
			if r.err != nil {
				return nil, fmt.Errorf("experiment: campaign %s: %w", c.Name, r.err)
			}
		}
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
