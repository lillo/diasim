package core

import (
	"fmt"
	"sort"
	"strings"
)

// DumpNodes renders the final state of every node (status, Byzantine flag,
// restart count and state variables, keys sorted) for the golden tests.
func DumpNodes(s *Simulator) string {
	var b strings.Builder
	for _, id := range s.cfg.Nodes {
		n := s.nodes[id]
		status := "ALIVE"
		if n.crashed {
			status = "CRASHED"
		}
		fmt.Fprintf(&b, "node %s status=%v byzantine=%v restarts=%d\n",
			id, status, n.byzantine, n.restartCount)
		keys := make([]string, 0, len(n.state))
		for k := range n.state {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "  %s = %v\n", k, n.state[k])
		}
	}
	return b.String()
}
