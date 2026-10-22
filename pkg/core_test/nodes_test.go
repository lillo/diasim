package core_test

import (
	"strings"
	"sync"
	"testing"

	"github.com/lillo/diasim/pkg/core"
)

// The table of nodes and the printing of values that hold node IDs
// (Nodes.Sprint), which the trace and replay rely on: a value must print
// the same, by name, in every run.

// TestNodesTable: IDs are 1 ... n in the order of the names, NoNode is
// none of them, and names and IDs map to each other.
func TestNodesTable(t *testing.T) {
	ns := core.NewNodes("X", "Y", "Z")
	for i, name := range []string{"X", "Y", "Z"} {
		id := ns.ID(name)
		if id == core.NoNode || ns.Name(id) != name || ns.Index(id) != i || ns.At(i) != id || !ns.Has(id) {
			t.Errorf("%s: id %v, name %q, index %d", name, id, ns.Name(id), ns.Index(id))
		}
	}
	if ns.Has(core.NoNode) {
		t.Error("NoNode is a node")
	}
	if _, ok := ns.Lookup("W"); ok {
		t.Error("Lookup found a node that does not exist")
	}
	expect(t, "All", ns.All(), ns.IDs("X", "Y", "Z"))
}

// Types holding node IDs at every depth, recursive ones included. Each test
// declares its own, because what Sprint learns about a type is kept.
type (
	spPair struct {
		From, To core.NodeID
		N        int
	}
	spList struct {
		Who  core.NodeID
		Next *spList
	}
	spTree struct {
		Who      core.NodeID
		Children []*spTree
		Peers    map[core.NodeID]*spTree
	}
	spWrap struct{ Items []*spPair }
)

// TestSprint: every node ID inside a value is printed by name, at any
// depth and through pointers, maps and recursive types; the output never
// shows a memory address, and is the same whatever was printed before.
func TestSprint(t *testing.T) {
	ns := core.NewNodes("A", "B", "C")
	a, b, c := ns.ID("A"), ns.ID("B"), ns.ID("C")
	leaf := &spTree{Who: c}
	cases := []struct {
		v    any
		want string
	}{
		{a, "A"},
		{[]core.NodeID{b, a}, "[B A]"},
		{map[core.NodeID]int{b: 2, a: 1}, "map[A:1 B:2]"},
		{spPair{a, b, 7}, "{A B 7}"},
		{&spPair{a, b, 7}, "&{A B 7}"},
		{[]*spPair{{a, b, 1}}, "[{A B 1}]"},
		{spWrap{[]*spPair{{c, a, 2}}}, "{[{C A 2}]}"},
		{&spList{Who: a, Next: &spList{Who: b}}, "&{A {B <nil>}}"},
		{[]*spList{{Who: c}}, "[{C <nil>}]"},
		{spTree{Who: a, Children: []*spTree{leaf}, Peers: map[core.NodeID]*spTree{b: leaf}}, "{A [{C [] map[]}] map[B:{C [] map[]}]}"},
		{"plain text", "plain text"},
		{42, "42"},
	}
	for _, tc := range cases {
		if got := ns.Sprint(tc.v); got != tc.want {
			t.Errorf("Sprint(%T) = %s, want %s", tc.v, got, tc.want)
		}
	}
}

// TestSprintCycle: a value that refers to itself is printed, and the
// printing ends.
func TestSprintCycle(t *testing.T) {
	type ring struct {
		Who  core.NodeID
		Next *ring
	}
	ns := core.NewNodes("A", "B")
	x := &ring{Who: ns.ID("A")}
	x.Next = &ring{Who: ns.ID("B"), Next: x}
	got := ns.Sprint(x)
	if !strings.HasPrefix(got, "&{A {B ") || strings.Contains(got, "0x") {
		t.Errorf("Sprint of a cycle = %s", got)
	}
}

// TestSprintConcurrentFirstUse: values of a type never printed before,
// printed by many goroutines at once (as the runs of a campaign do), all
// print the same.
func TestSprintConcurrentFirstUse(t *testing.T) {
	type msg struct {
		Hops []core.NodeID
		Back *msg
	}
	ns := core.NewNodes("A", "B")
	v := msg{Hops: []core.NodeID{ns.ID("B")}, Back: &msg{Hops: []core.NodeID{ns.ID("A")}}}
	want := "{[B] {[A] <nil>}}"
	var wg sync.WaitGroup
	got := make([]string, 64)
	for i := range got {
		wg.Add(1)
		go func() { defer wg.Done(); got[i] = ns.Sprint(v) }()
	}
	wg.Wait()
	for i, g := range got {
		if g != want {
			t.Fatalf("goroutine %d printed %s, want %s", i, g, want)
		}
	}
}
