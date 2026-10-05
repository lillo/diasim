package thesis

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"diasim/pkg/experiment"
)

// Main is the command line of the thesis campaigns. Without flags it
// reproduces the thesis and writes its CSV file to csvPath; with -full it
// runs the D0 campaign and writes the results (runs.jsonl, summary.csv,
// summary.md, campaign.json) to -out.
func Main(campaign func(Mode) experiment.Campaign, writeCSV func(io.Writer, *experiment.Results) error, csvPath string) {
	full := flag.Bool("full", false, "run the full campaign (replications, several n, standard measures, analyses)")
	ns := flag.String("n", "7,13,31,61", "sizes of the full campaign")
	min := flag.Int("min", 100, "replicas per point (full campaign)")
	max := flag.Int("max", 1000, "maximum replicas per point near the thresholds (full campaign)")
	half := flag.Float64("halfwidth", 0.05, "half-width of the intervals that stops adding replicas (full campaign)")
	out := flag.String("out", "", "directory of the results (default: results/<campaign>)")
	workers := flag.Int("workers", 0, "parallel runs (default: every core)")
	reanalyze := flag.String("reanalyze", "", "recompute summary.csv and summary.md of the full campaign in this directory from its runs.jsonl, without running it (same -n as the run)")
	flag.Parse()

	m := Mode{Full: *full, Min: *min, Max: *max, HalfWidth: *half}
	for _, s := range strings.Split(*ns, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil || n < 4 {
			fmt.Fprintf(os.Stderr, "-n: bad size %q\n", s)
			os.Exit(2)
		}
		m.Ns = append(m.Ns, n)
	}
	c := campaign(m)
	if *reanalyze != "" {
		if !m.Full {
			fmt.Fprintln(os.Stderr, "-reanalyze applies to the full campaign: add -full")
			os.Exit(2)
		}
		res, err := c.Reanalyze(*reanalyze)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		res.Print(os.Stdout)
		fmt.Printf("\nSummary of %d runs rewritten in %s\n", len(res.Runs), *reanalyze)
		return
	}
	opt := experiment.Options{Workers: *workers, Progress: os.Stderr}
	if m.Full {
		opt.Out = *out
		if opt.Out == "" {
			opt.Out = "results/" + c.Name
		}
	}
	res, err := c.Run(opt)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if m.Full {
		res.Print(os.Stdout)
		fmt.Printf("\nResults written to %s\n", opt.Out)
		return
	}
	f, err := os.Create(csvPath)
	if err == nil {
		err = writeCSV(f, res)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%d runs of the thesis campaign written to %s\n", len(res.Runs), csvPath)
}
