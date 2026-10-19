// Command benchmark measures how DIASIM scales: for each scenario of
// internal/bench (an algorithm on a topology of n nodes) it measures the
// time to build the topology, the time of the run, the events, the events
// per second and the peak memory of the process.
//
//	go run ./cmd/benchmark                    # the quick suite -> results/benchmark.csv
//	go run ./cmd/benchmark -suite full        # up to 10^6 nodes
//	go run ./cmd/benchmark -only flood/random/1000000 -cpuprofile cpu.out -memprofile mem.out
//
// Every run executes in a child process of its own, so that its peak
// memory (the maximum resident set size) is its own and not that of the
// runs before it. -only runs one scenario in this process, with the
// profiles requested: CPU (-cpuprofile), heap after the run (-memprofile),
// execution trace (-trace); read them with go tool pprof and go tool trace.
package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"runtime/trace"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lillo/diasim/internal/bench"
	"github.com/lillo/diasim/pkg/core"
)

// suites are the scenarios of each suite, without the seed.
var suites = map[string][]bench.Scenario{
	"quick": {
		{Algorithm: "flood", Topology: "ring", N: 10_000},
		{Algorithm: "flood", Topology: "ring", N: 100_000},
		{Algorithm: "flood", Topology: "random", N: 10_000},
		{Algorithm: "flood", Topology: "random", N: 100_000},
		{Algorithm: "flood", Topology: "mesh", N: 1_000},
		{Algorithm: "bracha", Topology: "mesh", N: 100},
		{Algorithm: "raft", Topology: "mesh", N: 100},
	},
	"full": {
		{Algorithm: "flood", Topology: "ring", N: 10_000},
		{Algorithm: "flood", Topology: "ring", N: 100_000},
		{Algorithm: "flood", Topology: "ring", N: 1_000_000},
		{Algorithm: "flood", Topology: "random", N: 10_000},
		{Algorithm: "flood", Topology: "random", N: 100_000},
		{Algorithm: "flood", Topology: "random", N: 1_000_000},
		{Algorithm: "flood", Topology: "mesh", N: 1_000},
		{Algorithm: "flood", Topology: "mesh", N: 3_000},
		{Algorithm: "bracha", Topology: "mesh", N: 100},
		{Algorithm: "bracha", Topology: "mesh", N: 300},
		{Algorithm: "raft", Topology: "mesh", N: 100},
		{Algorithm: "raft", Topology: "mesh", N: 1_000},
	},
}

// result is what one run measures; a child process prints it as JSON.
type result struct {
	Scenario   string  `json:"scenario"`
	Seed       int64   `json:"seed"`
	BuildMS    float64 `json:"build_ms"` // topology
	RunMS      float64 `json:"run_ms"`   // core.New and Run
	Events     int     `json:"events"`
	EventsPerS float64 `json:"events_per_s"`
	NsPerEvent float64 `json:"ns_per_event"`
	PeakRSSMB  float64 `json:"peak_rss_mb"`
	AllocMB    float64 `json:"alloc_mb"` // allocated during the whole process
	Mallocs    uint64  `json:"mallocs"`
	NumGC      uint32  `json:"num_gc"`
	Done       bool    `json:"done"`
}

func main() {
	suite := flag.String("suite", "quick", "the scenarios to run: quick or full")
	reps := flag.Int("reps", 3, "repetitions of every scenario, with seeds 1, 2, ...")
	out := flag.String("out", "results/benchmark.csv", "the CSV file of the results")
	only := flag.String("only", "", "run one scenario, algorithm/topology/n, in this process")
	seed := flag.Int64("seed", 1, "the seed, with -only")
	cpuProfile := flag.String("cpuprofile", "", "with -only: write a CPU profile")
	memProfile := flag.String("memprofile", "", "with -only: write a heap profile after the run")
	traceFile := flag.String("trace", "", "with -only: write an execution trace")
	child := flag.Bool("child", false, "internal: run -only and print the result as JSON")
	flag.Parse()

	if *only != "" {
		s, err := parse(*only, *seed)
		if err != nil {
			fail(err)
		}
		r := runOne(s, *cpuProfile, *memProfile, *traceFile)
		if *child {
			if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
				fail(err)
			}
			return
		}
		printHeader()
		printRow(r)
		return
	}

	scenarios, ok := suites[*suite]
	if !ok {
		fail(fmt.Errorf("unknown suite %q (quick or full)", *suite))
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fail(err)
	}
	f, err := os.Create(*out)
	if err != nil {
		fail(err)
	}
	defer f.Close()
	w := csv.NewWriter(f)
	defer w.Flush()
	w.Write([]string{"algorithm", "topology", "n", "seed", "build_ms", "run_ms", "events",
		"events_per_s", "ns_per_event", "peak_rss_mb", "alloc_mb", "mallocs", "num_gc", "done"})

	fmt.Printf("DIASIM benchmark, suite %s: %s, %s/%s, %d CPUs, %d repetitions\n\n",
		*suite, runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), *reps)
	printHeader()
	for _, s := range scenarios {
		for rep := 1; rep <= *reps; rep++ {
			s.Seed = int64(rep)
			r, err := runChild(s)
			if err != nil {
				fail(fmt.Errorf("%v: %w", s, err))
			}
			printRow(r)
			w.Write([]string{s.Algorithm, s.Topology, strconv.Itoa(s.N), strconv.FormatInt(r.Seed, 10),
				ftoa(r.BuildMS), ftoa(r.RunMS), strconv.Itoa(r.Events), ftoa(r.EventsPerS),
				ftoa(r.NsPerEvent), ftoa(r.PeakRSSMB), ftoa(r.AllocMB),
				strconv.FormatUint(r.Mallocs, 10), strconv.FormatUint(uint64(r.NumGC), 10),
				strconv.FormatBool(r.Done)})
			w.Flush()
		}
	}
	fmt.Printf("\nResults written to %s\n", *out)
}

// runChild runs one scenario in a child process and reads its result.
func runChild(s bench.Scenario) (result, error) {
	exe, err := os.Executable()
	if err != nil {
		return result{}, err
	}
	name := fmt.Sprintf("%s/%s/%d", s.Algorithm, s.Topology, s.N)
	cmd := exec.Command(exe, "-child", "-only", name, "-seed", strconv.FormatInt(s.Seed, 10))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return result{}, fmt.Errorf("%w: %s", err, stderr.String())
	}
	var r result
	err = json.Unmarshal(stdout.Bytes(), &r)
	return r, err
}

// runOne runs a scenario in this process, with the profiles requested.
func runOne(s bench.Scenario, cpuProfile, memProfile, traceFile string) result {
	nodes := core.Numbered("N", s.N)
	start := time.Now()
	topo := s.Graph(nodes)
	build := time.Since(start)
	cfg, done := s.Config(nodes, topo)

	if cpuProfile != "" {
		f := create(cpuProfile)
		defer f.Close()
		if err := pprof.StartCPUProfile(f); err != nil {
			fail(err)
		}
		defer pprof.StopCPUProfile()
	}
	if traceFile != "" {
		f := create(traceFile)
		defer f.Close()
		if err := trace.Start(f); err != nil {
			fail(err)
		}
		defer trace.Stop()
	}

	start = time.Now()
	sim := core.New(cfg)
	events := sim.Run()
	run := time.Since(start)

	if memProfile != "" {
		f := create(memProfile)
		defer f.Close()
		runtime.GC()
		if err := pprof.WriteHeapProfile(f); err != nil {
			fail(err)
		}
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	var ru syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru) // Maxrss in KiB on Linux
	return result{
		Scenario:   s.String(),
		Seed:       s.Seed,
		BuildMS:    millis(build),
		RunMS:      millis(run),
		Events:     events,
		EventsPerS: float64(events) / run.Seconds(),
		NsPerEvent: float64(run.Nanoseconds()) / float64(events),
		PeakRSSMB:  float64(ru.Maxrss) / 1024,
		AllocMB:    float64(ms.TotalAlloc) / (1 << 20),
		Mallocs:    ms.Mallocs,
		NumGC:      ms.NumGC,
		Done:       done(sim),
	}
}

func parse(name string, seed int64) (bench.Scenario, error) {
	parts := strings.Split(name, "/")
	if len(parts) != 3 {
		return bench.Scenario{}, fmt.Errorf("-only %q: want algorithm/topology/n", name)
	}
	n, err := strconv.Atoi(parts[2])
	if err != nil {
		return bench.Scenario{}, fmt.Errorf("-only %q: %w", name, err)
	}
	s := bench.Scenario{Algorithm: parts[0], Topology: parts[1], N: n, Seed: seed}
	return s, s.Validate()
}

func printHeader() {
	fmt.Printf("%-26s %4s %10s %10s %10s %12s %9s %9s %5s\n",
		"scenario", "seed", "build ms", "run ms", "events", "events/s", "ns/event", "peak MB", "done")
}

func printRow(r result) {
	fmt.Printf("%-26s %4d %10.1f %10.1f %10d %12.0f %9.0f %9.0f %5v\n",
		r.Scenario, r.Seed, r.BuildMS, r.RunMS, r.Events, r.EventsPerS, r.NsPerEvent, r.PeakRSSMB, r.Done)
}

func millis(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
func ftoa(x float64) string          { return strconv.FormatFloat(x, 'f', 2, 64) }

func create(path string) *os.File {
	f, err := os.Create(path)
	if err != nil {
		fail(err)
	}
	return f
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "benchmark:", err)
	os.Exit(1)
}
