package core

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// DumpNodes renders the final state of every node (status, Byzantine flag,
// restart count and state variables, keys sorted) for the golden tests.
// Variables holding nil or an empty map, slice or string are omitted: to an
// algorithm they are indistinguishable from unset ones (Key.Get returns the
// same value), and NewKeyWith stores the initial value when it is first read.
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
			if isEmpty(n.state[k]) {
				continue
			}
			fmt.Fprintf(&b, "  %s = %v\n", k, n.state[k])
		}
		skeys := make([]string, 0, len(n.stable))
		for k := range n.stable {
			skeys = append(skeys, k)
		}
		sort.Strings(skeys)
		for _, k := range skeys {
			if !isEmpty(n.stable[k]) {
				fmt.Fprintf(&b, "  stable %s = %v\n", k, n.stable[k])
			}
		}
	}
	return b.String()
}

func isEmpty(v any) bool {
	if v == nil {
		return true
	}
	switch r := reflect.ValueOf(v); r.Kind() {
	case reflect.Map, reflect.Slice, reflect.String:
		return r.Len() == 0
	}
	return false
}
