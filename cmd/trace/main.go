// Command trace shows a trace saved as JSON Lines (trace.NewJSONWriter),
// grouped by step: each event of a node with everything it caused.
//
//	go run ./cmd/trace run.jsonl                 # the whole run
//	go run ./cmd/trace -node N3 run.jsonl        # what involves N3
//	go run ./cmd/trace -msg N0#2 run.jsonl       # the history of one message
//	go run ./cmd/trace -from 10 -to 20 run.jsonl # a time window
//	go run ./cmd/trace -level info run.jsonl     # hide debug records
//	go run ./cmd/trace -counts run.jsonl         # records per kind
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/trace"
)

func main() {
	node := flag.String("node", "", "show the steps that involve this node")
	msg := flag.String("msg", "", "show the history of this message (sender#n)")
	from := flag.Int64("from", 0, "start of the time window")
	to := flag.Int64("to", 0, "end of the time window (0: none)")
	level := flag.String("level", "debug", "lowest level shown: debug, info, warn")
	counts := flag.Bool("counts", false, "print the number of records of each kind")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: trace [flags] run.jsonl")
		flag.PrintDefaults()
		os.Exit(2)
	}
	recs, err := trace.ReadJSONFile(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if *counts {
		c := trace.Counter{}
		for _, r := range recs {
			c.Emit(r)
		}
		kinds := make([]core.Kind, 0, len(c))
		for k := range c {
			kinds = append(kinds, k)
		}
		sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })
		for _, k := range kinds {
			fmt.Printf("%-16s %d\n", k, c[k])
		}
		return
	}

	f := trace.Filter{Node: core.NodeID(*node), From: *from, To: *to}
	switch strings.ToLower(*level) {
	case "info":
		f.MinLevel = core.LevelInfo
	case "warn":
		f.MinLevel = core.LevelWarn
	}
	if *msg != "" {
		i := strings.LastIndex(*msg, "#")
		seq, err := strconv.ParseInt((*msg)[i+1:], 10, 64)
		if i < 0 || err != nil {
			fmt.Fprintln(os.Stderr, "-msg: expected sender#n, e.g. N0#2")
			os.Exit(2)
		}
		f.Msg = core.MsgID{From: core.NodeID((*msg)[:i]), Seq: seq}
	}
	if err := trace.WriteSteps(os.Stdout, recs, f); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
