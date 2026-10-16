package campaigns

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/lillo/diasim/pkg/experiment"
)

// Main is the command line of a reference campaign. By default it runs the
// quick campaign; with -full the full one. The results (runs.jsonl,
// summary.csv, summary.md, campaign.json) go to -out, by default
// results/<campaign> (results/<campaign>-quick for the quick one). The
// analysis of the results is in pydiasim/examples.
func Main(campaign func(Mode) experiment.Campaign) {
	full := flag.Bool("full", false, "run the full campaign (several n, independent replications with sequential stopping)")
	ns := flag.String("n", "7,13,31,61", "sizes of the full campaign")
	min := flag.Int("min", 100, "replicas per scenario (full campaign)")
	max := flag.Int("max", 1000, "maximum replicas per scenario near the thresholds (full campaign)")
	half := flag.Float64("halfwidth", 0.05, "half-width of the intervals that stops adding replicas (full campaign)")
	out := flag.String("out", "", "directory of the results (default: results/<campaign>, results/<campaign>-quick)")
	workers := flag.Int("workers", 0, "parallel runs (default: every core)")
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
	dir := *out
	if dir == "" {
		dir = "results/" + c.Name
		if !m.Full {
			dir += "-quick"
		}
	}
	res, err := c.Run(experiment.Options{Out: dir, Workers: *workers, Progress: os.Stderr})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	res.Print(os.Stdout)
	fmt.Printf("\nResults written to %s\n", dir)
}
