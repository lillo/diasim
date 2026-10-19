package faults_test

import (
	"reflect"
	"testing"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/faults"
)

func TestSchedules(t *testing.T) {
	nodes := core.Numbered("N", 4)
	got := append(faults.Crash(nodes.IDs("N1"), 2), faults.CrashRecover(nodes.IDs("N2", "N3"), 3, 7)...)
	want := core.Schedule{
		{Node: nodes.ID("N1"), At: 2},
		{Node: nodes.ID("N2"), At: 3, Until: 7},
		{Node: nodes.ID("N3"), At: 3, Until: 7},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if s := faults.Crash(nil, 1); len(s) != 0 {
		t.Errorf("no nodes: %v", s)
	}
}
