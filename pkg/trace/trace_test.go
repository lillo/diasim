package trace_test

import (
	"bytes"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/topology"
	"github.com/lillo/diasim/pkg/trace"
)

var bothModes = []core.ExecutionMode{core.ModeSequential, core.ModeParallel}

// linkDelays is a delay model with fixed delays per link, independent of the
// random streams.
type linkDelays map[[2]core.NodeID]int64

func (d linkDelays) Delay(from, to core.NodeID, _ any) int64 { return d[[2]core.NodeID{from, to}] }

var ringDelays = linkDelays{{"A", "B"}: 2, {"A", "D"}: 1, {"D", "C"}: 3, {"B", "C"}: 1}

// ringRun is the flooding of the README example: a ring of four nodes, C
// crashes at time 2.
func ringRun(mode core.ExecutionMode, sinks ...core.Sink) *core.Simulator {
	ids := []core.NodeID{"A", "B", "C", "D"}
	sim := core.New(core.SimConfig{
		Nodes: ids, Topology: topology.Ring(ids),
		Algorithm: &naiveflood.Algorithm{Initiator: "A", Value: 42},
		Delay:     ringDelays, Seed: 7,
		LogOutput: io.Discard, Mode: mode, Trace: sinks,
		Failures: core.Schedule{{Node: "C", At: 2}},
	})
	sim.Run()
	return sim
}

func TestJSONRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	w := trace.NewJSONWriter(&buf)
	sim := ringRun(core.ModeSequential, w)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := trace.ReadJSON(&buf)
	if err != nil {
		t.Fatal(err)
	}
	want := sim.Logger().Records()
	if len(got) != len(want) {
		t.Fatalf("read %d records, wrote %d", len(got), len(want))
	}
	for i := range want {
		w := want[i]
		if w.Payload != nil {
			w.Payload = fmt.Sprintf("%v", w.Payload) // payloads come back as text
		}
		if !reflect.DeepEqual(got[i], w) {
			t.Fatalf("record %d:\n read  %+v\n wrote %+v", i, got[i], w)
		}
	}
}

const ringSteps = `t=0     C     scheduled: crash of C at t=2
t=0           simulation starts (4 nodes)
t=0     A     start
              output deliver = 42
              send A#1 → B  NAIVE_FLOOD(42)  arrives t=2
              send A#2 → D  NAIVE_FLOOD(42)  arrives t=1
t=0     B     start
t=0     C     start
t=0     D     start
t=1     D     ← A#2 from A  NAIVE_FLOOD(42)
              output deliver = 42
              send D#1 → C  NAIVE_FLOOD(42)  arrives t=4
t=2     C     ✗ CRASH
t=2     B     ← A#1 from A  NAIVE_FLOOD(42)
              output deliver = 42
              send B#1 → C  NAIVE_FLOOD(42)  arrives t=3
t=3     C     ✗ B#1 from B dropped: node crashed
t=4           simulation ends (9 steps)
t=4     C     ✗ D#1 from D dropped: node crashed
`

func TestWriteSteps(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			recs := ringRun(mode).Logger().Records()
			var b strings.Builder
			if err := trace.WriteSteps(&b, recs, trace.Filter{}); err != nil {
				t.Fatal(err)
			}
			// The same execution gives the same view in both engines (but
			// for the run header, which names the engine).
			got := b.String()
			if !strings.HasPrefix(got, "t=0           run: seed=7 mode="+string(mode)+" nodes=4 delay=trace_test.linkDelays\n") {
				t.Errorf("run header: %s", strings.SplitN(got, "\n", 2)[0])
			}
			if got = strings.SplitN(got, "\n", 2)[1]; got != ringSteps {
				t.Errorf("steps:\n%s\nwant:\n%s", got, ringSteps)
			}
		})
	}
}

func TestFilters(t *testing.T) {
	recs := ringRun(core.ModeSequential).Logger().Records()
	show := func(f trace.Filter) string {
		var b strings.Builder
		trace.WriteSteps(&b, recs, f)
		return b.String()
	}
	byNode := show(trace.Filter{Node: "B"})
	for _, want := range []string{"t=0     A ", "send A#1 → B", "t=0     B     start", "← A#1 from A", "send B#1 → C", "✗ B#1 from B dropped"} {
		if !strings.Contains(byNode, want) {
			t.Errorf("node filter: missing %q in\n%s", want, byNode)
		}
	}
	if strings.Contains(byNode, "D#1") || strings.Contains(byNode, "t=0     C") {
		t.Errorf("node filter shows steps not involving B:\n%s", byNode)
	}
	byMsg := show(trace.Filter{Msg: core.MsgID{From: "D", Seq: 1}})
	want := "t=1     D     ← A#2 from A  NAIVE_FLOOD(42)\n              send D#1 → C  NAIVE_FLOOD(42)  arrives t=4\nt=4     C     ✗ D#1 from D dropped: node crashed\n"
	if byMsg != want {
		t.Errorf("message filter:\n%s\nwant:\n%s", byMsg, want)
	}
	window := show(trace.Filter{From: 2, To: 3})
	if strings.Contains(window, "t=1 ") || strings.Contains(window, "t=4 ") || !strings.Contains(window, "t=3 ") {
		t.Errorf("window filter:\n%s", window)
	}
}

func TestDiscardTraceAndCounter(t *testing.T) {
	for _, mode := range bothModes {
		t.Run(string(mode), func(t *testing.T) {
			kept := trace.Counter{}
			ringRun(mode, kept)
			ids := []core.NodeID{"A", "B", "C", "D"}
			counter := trace.Counter{}
			sim := core.New(core.SimConfig{
				Nodes: ids, Topology: topology.Ring(ids),
				Algorithm: &naiveflood.Algorithm{Initiator: "A", Value: 42},
				Delay:     ringDelays, Seed: 7,
				LogOutput: io.Discard, Mode: mode, Trace: []core.Sink{counter},
				Failures: core.Schedule{{Node: "C", At: 2}}, DiscardTrace: true,
			})
			sim.Run()
			if n := len(sim.Logger().Records()); n != 0 {
				t.Errorf("DiscardTrace kept %d records", n)
			}
			if !reflect.DeepEqual(counter, kept) || counter[core.KindMsgDeliver] != 2 || counter[core.KindMsgDrop] != 2 {
				t.Errorf("counts = %v, want %v with 2 deliveries and 2 drops", counter, kept)
			}
		})
	}
}
