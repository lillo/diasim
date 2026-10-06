package faults_test

import (
	"io"
	"reflect"
	"testing"

	"diasim/pkg/core"
	"diasim/pkg/faults"
	"diasim/pkg/topology"
)

type idle struct{}

func (idle) OnStart(*core.Node)                 {}
func (idle) OnMessage(*core.Node, core.Message) {}
func (idle) OnTick(*core.Node)                  {}

func TestCombineKeepsEveryFailure(t *testing.T) {
	net := faults.Net{IDs: core.IDs("N", 4)}
	fl := faults.Combine(
		faults.Crash(net.Nodes("N1"), 2),
		faults.CrashRecover(net.Nodes("N2"), 3, 7),
		faults.CrashRecover(net.Nodes("N2"), 10, 12),
	)
	want := core.Schedule{
		{Node: "N1", At: 2},
		{Node: "N2", At: 3, Until: 7},
		{Node: "N2", At: 10, Until: 12},
	}
	if !reflect.DeepEqual(fl.Failures, want) {
		t.Errorf("schedules combine into %v, want %v", fl.Failures, want)
	}

	// A schedule and a random model: the outages of both happen.
	fl = faults.Combine(
		faults.Crash(net.Nodes("N1"), 2),
		faults.Failures(&core.FailureConfig{NodeFailureRate: 0.5, FailureDurationMin: 5, FailureDurationMax: 5}),
	)
	cfg := core.SimConfig{Nodes: net.IDs, Topology: topology.Ring(net.IDs), Algorithm: idle{}, LogOutput: io.Discard, MaxTime: 100}
	fl.Apply(&cfg)
	sim := core.New(cfg)
	sim.Run()
	crashes := 0
	for _, r := range sim.Logger().Records() {
		if r.Kind == core.KindNodeCrash {
			crashes++
		}
	}
	if crashes < 2 || !sim.IsCrashed("N1") {
		t.Errorf("%d crashes, N1 crashed %v: want the scheduled one and the random ones", crashes, sim.IsCrashed("N1"))
	}
}
