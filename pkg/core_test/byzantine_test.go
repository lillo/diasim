package core

import (
	"fmt"
	"io"
	"math"
	"reflect"
	"testing"

	"github.com/lillo/diasim/examples/broadcast/ackflood"
	"github.com/lillo/diasim/examples/broadcast/bracha"
	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/examples/consensus/raft"
	"github.com/lillo/diasim/examples/election/bully"
	"github.com/lillo/diasim/pkg/adversary"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/topology"
)

// makeIDs returns n nodes N0 ... N(n-1) and their IDs, in order.
func makeIDs(n int) (core.Nodes, []core.NodeID) {
	nodes := core.Numbered("N", n)
	return nodes, nodes.All()
}

// ── Bracha: no failures (baseline) ──────────────────────────────────────────

func TestBrachaNoFailures(t *testing.T) {
	nodes, ids := makeIDs(7)
	sim := core.New(core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
		Algorithm: &bracha.Algorithm{Broadcaster: nodes.ID("N0"), Value: "hello", F: 2},
		Delay:     &core.FixedDelay{Min: 1, Max: 1}, Seed: 42,
		LogOutput: io.Discard,
	})
	sim.Run()

	if !bracha.AllCorrectDelivered(sim, ids, "hello") {
		for _, id := range ids {
			t.Logf("  %s: delivered=%v", sim.Name(id), bracha.Delivered(sim, id))
		}
		t.Fatal("not all nodes delivered")
	}
}

// ── Bracha: Byzantine with silent adversary (up to f < n/3) ─────────────────

func TestBrachaByzantineSilent(t *testing.T) {
	for _, n := range []int{4, 7, 10, 13} {
		f := (n - 1) / 3 // max Byzantine faults
		t.Run(fmt.Sprintf("n=%d_f=%d", n, f), func(t *testing.T) {
			nodes, ids := makeIDs(n)
			// Make the last f nodes Byzantine (never the broadcaster N0).
			byzNodes := make([]core.NodeID, f)
			for i := 0; i < f; i++ {
				byzNodes[i] = ids[n-1-i]
			}

			sim := core.New(core.SimConfig{
				Nodes: nodes, Topology: topology.FullMesh(nodes),
				Algorithm: &bracha.Algorithm{Broadcaster: nodes.ID("N0"), Value: "secure", F: f},
				Delay:     &core.FixedDelay{Min: 1, Max: 1}, Seed: 42,
				LogOutput: io.Discard,
				Byzantine: &core.ByzantineConfig{
					FixedByzantineNodes: byzNodes,
					Adversary:           adversary.Intercept(adversary.Silent{}),
				},
			})
			sim.Run()

			d, total := bracha.CountCorrectDeliveries(sim, ids, "secure")
			if d != total {
				t.Errorf("n=%d f=%d: only %d/%d correct nodes delivered", n, f, d, total)
			}
		})
	}
}

// ── Bracha: Byzantine with corrupting adversary ─────────────────────────────

func TestBrachaByzantineCorrupting(t *testing.T) {
	for _, n := range []int{7, 10, 13} {
		f := (n - 1) / 3
		t.Run(fmt.Sprintf("n=%d_f=%d", n, f), func(t *testing.T) {
			nodes, ids := makeIDs(n)
			byzNodes := make([]core.NodeID, f)
			for i := 0; i < f; i++ {
				byzNodes[i] = ids[n-1-i]
			}

			sim := core.New(core.SimConfig{
				Nodes: nodes, Topology: topology.FullMesh(nodes),
				Algorithm: &bracha.Algorithm{Broadcaster: nodes.ID("N0"), Value: "truth", F: f},
				Delay:     &core.FixedDelay{Min: 1, Max: 1}, Seed: 42,
				LogOutput: io.Discard,
				Byzantine: &core.ByzantineConfig{
					FixedByzantineNodes: byzNodes,
					Adversary:           adversary.Intercept(adversary.Corrupting{CorruptedValue: bracha.Msg{Kind: "ECHO", Value: "lies"}}),
				},
			})
			sim.Run()

			d, total := bracha.CountCorrectDeliveries(sim, ids, "truth")
			if d != total {
				t.Errorf("n=%d f=%d: only %d/%d correct nodes delivered truth", n, f, d, total)
			}

			// Verify no correct node delivered "lies".
			dLies, _ := bracha.CountCorrectDeliveries(sim, ids, "lies")
			if dLies > 0 {
				t.Errorf("n=%d f=%d: %d correct nodes delivered corrupted value!", n, f, dLies)
			}
		})
	}
}

// ── Flooding naive: fails under crash ───────────────────────────────────────

func TestFloodingNaiveFailsUnderCrash(t *testing.T) {
	nodes, ids := makeIDs(10)
	sim := core.New(core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
		Algorithm: &naiveflood.Algorithm{Initiator: nodes.ID("N0"), Value: "data"},
		Delay:     &core.FixedDelay{Min: 1, Max: 1}, Seed: 42,
		LogOutput: io.Discard,
		Failures: &core.FailureConfig{
			NodeFailureRate:    0.30,
			FailureDurationMin: 100, // effectively permanent
			FailureDurationMax: 100,
			FirstFailureAfter:  1,
		},
	})
	sim.Run()

	// With no retry mechanism, some nodes may not receive the value.
	// This is expected — naive flooding is not fault-tolerant.
	d, total := naiveflood.CountCorrectDeliveries(sim, ids, "data")
	t.Logf("naive flooding under crash: %d/%d correct nodes received", d, total)
}

// ── Flooding naive: fails under Byzantine ───────────────────────────────────

func TestFloodingNaiveFailsUnderByzantine(t *testing.T) {
	nodes, ids := makeIDs(10)
	sim := core.New(core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
		Algorithm: &naiveflood.Algorithm{Initiator: nodes.ID("N0"), Value: "real"},
		Delay:     &core.FixedDelay{Min: 1, Max: 1}, Seed: 42,
		LogOutput: io.Discard,
		Byzantine: &core.ByzantineConfig{
			FixedByzantineNodes: nodes.IDs("N1", "N2", "N3"),
			Adversary:           adversary.Intercept(adversary.Corrupting{CorruptedValue: naiveflood.Msg{Value: "fake"}}),
		},
	})
	sim.Run()

	// Byzantine nodes forward corrupted values. Naive flooding accepts them.
	d, total := naiveflood.CountCorrectDeliveries(sim, ids, "real")
	t.Logf("naive flooding under byzantine: %d/%d correct nodes got real value", d, total)
	// Some correct nodes may have received "fake" instead of "real".
	dFake, _ := naiveflood.CountCorrectDeliveries(sim, ids, "fake")
	t.Logf("naive flooding under byzantine: %d correct nodes got fake value", dFake)
}

// ── Flooding (with ACK): survives crash, fails under Byzantine ──────────────

func TestFloodingWithACKSurvivesCrash(t *testing.T) {
	nodes, ids := makeIDs(10)
	sim := core.New(core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
		Algorithm: &ackflood.Algorithm{Initiator: nodes.ID("N0"), Value: "data"},
		Delay:     &core.FixedDelay{Min: 1, Max: 1}, Seed: 42,
		LogOutput: io.Discard,
		Failures: &core.FailureConfig{
			NodeFailureRate:    0.20,
			FailureDurationMin: 5,
			FailureDurationMax: 10,
			FirstFailureAfter:  1,
		},
	})
	sim.Run()

	// Flooding with ACK and retry should deliver to all recovered nodes.
	d, total := ackflood.CountCorrectDeliveries(sim, ids, "data")
	t.Logf("flooding with ACK under crash: %d/%d correct nodes received", d, total)
	if d != total {
		t.Errorf("expected all %d correct nodes to receive, got %d", total, d)
	}
}

// NOTE: TestFloodingWithACKFailsUnderByzantine is intentionally not included.
// Flooding with ACK retries forever waiting for ACKs from Byzantine (silent)
// nodes, causing the simulation to never terminate. This is itself a failure
// mode: the algorithm is not Byzantine-fault-tolerant, and a Byzantine node
// can cause the initiator to retry indefinitely. This is a key motivation
// for using Bracha's algorithm instead.

// ── Bracha: resilience scaling (f from 0 to n/3) ────────────────────────────

func TestBrachaResilienceScaling(t *testing.T) {
	n := 31 // large enough to test several f values
	nodes, ids := makeIDs(n)
	maxF := (n - 1) / 3 // = 10

	for f := 0; f <= maxF; f++ {
		t.Run(fmt.Sprintf("f=%d", f), func(t *testing.T) {
			byzNodes := make([]core.NodeID, f)
			for i := 0; i < f; i++ {
				byzNodes[i] = ids[n-1-i]
			}

			sim := core.New(core.SimConfig{
				Nodes: nodes, Topology: topology.FullMesh(nodes),
				Algorithm: &bracha.Algorithm{Broadcaster: nodes.ID("N0"), Value: "scale", F: maxF},
				Delay:     &core.FixedDelay{Min: 1, Max: 1}, Seed: 42,
				LogOutput: io.Discard,
				Byzantine: &core.ByzantineConfig{
					FixedByzantineNodes: byzNodes,
					Adversary:           adversary.Intercept(adversary.Silent{}),
				},
			})
			sim.Run()

			d, total := bracha.CountCorrectDeliveries(sim, ids, "scale")
			if d != total {
				t.Errorf("f=%d: only %d/%d correct nodes delivered", f, d, total)
			}
		})
	}
}

// ── Bracha: breaks when f exceeds n/3 ───────────────────────────────────────

func TestBrachaBreaksOverThreshold(t *testing.T) {
	n := 10
	nodes, ids := makeIDs(n)
	f := (n - 1) / 3 // 3

	// Make f+1 = 4 nodes Byzantine (exceeds threshold).
	byzNodes := make([]core.NodeID, f+1)
	for i := 0; i <= f; i++ {
		byzNodes[i] = ids[n-1-i]
	}

	sim := core.New(core.SimConfig{
		Nodes: nodes, Topology: topology.FullMesh(nodes),
		Algorithm: &bracha.Algorithm{Broadcaster: nodes.ID("N0"), Value: "broken", F: f},
		Delay:     &core.FixedDelay{Min: 1, Max: 1}, Seed: 42,
		LogOutput: io.Discard,
		Byzantine: &core.ByzantineConfig{
			FixedByzantineNodes: byzNodes,
			Adversary:           adversary.Intercept(adversary.Silent{}),
		},
	})
	sim.Run()

	d, total := bracha.CountCorrectDeliveries(sim, ids, "broken")
	t.Logf("bracha over threshold: %d/%d correct nodes delivered (f+1=%d Byzantine, n=%d)",
		d, total, f+1, n)
	// With f+1 silent Byzantine nodes, some correct nodes may fail to deliver.
	// This is expected — the algorithm is only guaranteed for f < n/3.
}

// ── Robustness: no message of a Byzantine node crashes a correct one ─────────

// weirdAny are payload values of every shape, including values that are
// comparable by type but not as map keys (a struct whose field of type any
// holds a slice).
var weirdAny = []any{nil, []int{1}, map[string]int{"a": 1}, struct{ X any }{[]int{1}}, [1]any{[]int{2}},
	func() {}, -1, int64(math.MaxInt64), "", "x", 3.5, &struct{}{}, core.NodeID(99)}

// weird returns a variant of v with some fields replaced by unusual values
// of their type: arbitrary values in fields of type any, node IDs that are
// no node, negative or huge numbers, empty or odd slices.
func weird(v reflect.Value, r *core.Rand) reflect.Value {
	t := v.Type()
	switch {
	case t == reflect.TypeFor[core.NodeID]():
		return reflect.ValueOf([]core.NodeID{core.NoNode, -1, 99, 1}[r.IntN(4)])
	case t.Kind() == reflect.Interface:
		w := weirdAny[r.IntN(len(weirdAny))]
		if w == nil {
			return reflect.Zero(t)
		}
		return reflect.ValueOf(w)
	}
	out := reflect.New(t).Elem()
	out.Set(v)
	switch t.Kind() {
	case reflect.Int, reflect.Int64, reflect.Int32:
		out.SetInt([]int64{-1, 0, 1 << 40, math.MinInt64}[r.IntN(4)])
	case reflect.Bool:
		out.SetBool(!v.Bool())
	case reflect.Slice:
		n := r.IntN(3)
		s := reflect.MakeSlice(t, n, n)
		for i := range n {
			s.Index(i).Set(weird(reflect.Zero(t.Elem()), r))
		}
		out.Set(s)
	case reflect.Struct:
		for i := range t.NumField() {
			if t.Field(i).IsExported() && t.Field(i).Type.Kind() != reflect.String && r.IntN(2) == 0 {
				out.Field(i).Set(weird(v.Field(i), r))
			}
		}
	}
	return out
}

// garbler is an adversary whose puppets answer their events by sending
// variants of the algorithm's messages with unusual fields to everyone, up
// to 40 times each.
type garbler struct {
	adversary.Base
	samples []any // valid messages of the algorithm
	sent    map[core.NodeID]int
}

func (g *garbler) OnEvent(p *core.Puppet, _ core.Event) {
	if g.sent == nil {
		g.sent = map[core.NodeID]int{}
	}
	if g.sent[p.ID()] >= 40 {
		return
	}
	g.sent[p.ID()]++
	for range 3 {
		s := g.samples[p.Rand().IntN(len(g.samples))]
		p.Broadcast(weird(reflect.ValueOf(s), p.Rand()).Interface())
	}
}

// TestExamplesSurviveByzantineMessages: whatever a Byzantine node sends, a
// correct node of an example handles it without failing (a panic would end
// the run, and the campaign that runs it).
func TestExamplesSurviveByzantineMessages(t *testing.T) {
	nodes, ids := makeIDs(7)
	algos := []struct {
		name    string
		algo    core.Algorithm
		samples []any
	}{
		{"naiveflood", &naiveflood.Algorithm{Initiator: ids[0], Value: "v"}, []any{naiveflood.Msg{Value: "v"}}},
		{"ackflood", &ackflood.Algorithm{Initiator: ids[0], Value: "v"},
			[]any{ackflood.Msg{Kind: ackflood.Flood, Value: "v"}, ackflood.Msg{Kind: ackflood.Ack}, ackflood.Msg{Kind: ackflood.Hello}}},
		{"bracha", &bracha.Algorithm{Cluster: ids, Broadcaster: ids[0], Value: "v", F: 2},
			[]any{bracha.Msg{Kind: bracha.Send, Value: "v"}, bracha.Msg{Kind: bracha.Echo, Value: "v"}, bracha.Msg{Kind: bracha.Ready, Value: "v"}}},
		{"bully", &bully.Algorithm{Cluster: ids},
			[]any{bully.Election{}, bully.Answer{}, bully.Coordinator{}, bully.Heartbeat{}}},
		{"raft", &raft.Algorithm{Cluster: ids, Initiator: ids[0], Values: []any{"a"}},
			[]any{raft.RequestVote{Term: 1, Candidate: ids[6], LastLogIndex: 1, LastLogTerm: 1},
				raft.RequestVoteReply{Term: 1, VoteGranted: true},
				raft.AppendEntries{Term: 1, Leader: ids[6], PrevLogIndex: 1, PrevLogTerm: 1, Entries: []raft.Entry{{Term: 1, Value: "a"}}, LeaderCommit: 1},
				raft.AppendEntriesReply{Term: 1, Success: true, Match: 1}, raft.ClientRequest{Value: "a"}}},
	}
	for _, a := range algos {
		for seed := int64(1); seed <= 20; seed++ {
			func() {
				defer func() {
					if p := recover(); p != nil {
						t.Errorf("%s, seed %d: a correct node failed: %v", a.name, seed, p)
					}
				}()
				core.New(core.SimConfig{
					Nodes: nodes, Topology: topology.FullMesh(nodes), Algorithm: a.algo,
					Delay: &core.SeededDelay{Min: 1, Max: 5}, Seed: seed, LogOutput: io.Discard, MaxTime: 300,
					Byzantine: &core.ByzantineConfig{FixedByzantineNodes: ids[5:], Adversary: &garbler{samples: a.samples}},
				}).Run()
			}()
		}
	}
}
