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
// algorithm they are indistinguishable from unset ones (Var.Get returns the
// same value), and NewVarWith stores the initial value when it is first read.
func DumpNodes(s *Simulator) string {
	var b strings.Builder
	for _, id := range s.cfg.Nodes.All() {
		n := s.nodes[id]
		status := "ALIVE"
		if n.crashed {
			status = "CRASHED"
		}
		fmt.Fprintf(&b, "node %s status=%v byzantine=%v restarts=%d\n",
			s.cfg.Nodes.Name(id), status, n.byzantine, n.restartCount)
		for _, st := range []struct {
			prefix string
			vars   state
		}{{"", n.state}, {"stable ", n.stable}} {
			byName := map[string]any{}
			names := make([]string, 0, len(st.vars))
			for _, e := range st.vars {
				byName[slotName(e.slot)] = e.v
				names = append(names, slotName(e.slot))
			}
			sort.Strings(names)
			for _, k := range names {
				if !isEmpty(byName[k]) {
					fmt.Fprintf(&b, "  %s%s = %v\n", st.prefix, k, s.cfg.Nodes.Sprint(byName[k]))
				}
			}
		}
	}
	return b.String()
}

func isEmpty(v any) bool {
	if v == nil || v == any(NoNode) {
		return true
	}
	switch r := reflect.ValueOf(v); r.Kind() {
	case reflect.Map, reflect.Slice, reflect.String:
		return r.Len() == 0
	}
	return false
}
