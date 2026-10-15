// Lesson 13 of the tutorial (docs/tutorial/13-comparing-variants.md): the
// reliable flooding of lesson 6 with two retransmission intervals, compared
// on the same runs.
package main

import (
	"fmt"
	"os"

	"diasim/pkg/core"
	"diasim/pkg/experiment"
	"diasim/pkg/faults"
	"diasim/pkg/metrics"
	"diasim/pkg/network"
	"diasim/pkg/outputs"
)

// Msg carries the value, as in the previous lessons.
type Msg struct{ Value any }

// Ack acknowledges a Msg: the neighbour has the value.
type Ack struct{}

// String is how the trace shows the messages.
func (m Msg) String() string { return fmt.Sprintf("FLOOD(%v)", m.Value) }
func (Ack) String() string   { return "ACK" }

var (
	// On stable storage, they survive a crash: received, the node has
	// delivered; value, what it delivered.
	received = core.NewStableVar[bool]("received")
	value    = core.NewStableVar[any]("value")
	// pending: the neighbours that have not acknowledged the value yet.
	pending = core.NewVarWith("pending", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
)

// retry fires every RetryInterval while some neighbour has not acknowledged.
var retry = core.NewTimer("retry")

// Flood is flooding with acknowledgements.
type Flood struct {
	Initiator core.NodeID // the node that broadcasts
	Value     any         // what it broadcasts
	Retry     int64       // the period of the retransmissions
}

// OnStart runs when a node starts, and again when it recovers from a crash.
// The initiator delivers, unless it did before a crash; a node that has the
// value, at the start or after a restart, sends it to every neighbour: after
// a crash it no longer knows which of them acknowledged it.
func (a *Flood) OnStart(n *core.Node) {
	if n.ID() == a.Initiator && !received.Get(n) {
		a.deliver(n, a.Value)
	}
	if received.Get(n) {
		a.forward(n, "")
	}
}

// OnMessage runs when a message is delivered to a node.
func (a *Flood) OnMessage(n *core.Node, m core.Message) {
	switch msg := m.Payload.(type) {
	case Msg:
		n.Send(m.From, Ack{}) // every copy, also a duplicate: its ACK may have been lost
		if received.Get(n) {
			return
		}
		a.deliver(n, msg.Value)
		a.forward(n, m.From)
	case Ack:
		delete(pending.Get(n), m.From)
		if len(pending.Get(n)) == 0 {
			retry.Stop(n) // everybody has it: no more retransmissions
		}
	}
}

// OnTick runs when a timer fires: retransmit to the neighbours that have
// not acknowledged.
func (a *Flood) OnTick(n *core.Node) {
	if !retry.Fired(n) {
		return
	}
	// In neighbour order, not by ranging over the map: Go visits a map in a
	// random order, and the run would not be reproducible (lesson 3).
	for _, nb := range n.Neighbors() {
		if pending.Get(n)[nb] {
			n.Send(nb, Msg{Value: value.Get(n)})
		}
	}
}

// deliver records that the node has the value, and outputs it.
func (a *Flood) deliver(n *core.Node, v any) {
	received.Set(n, true)
	value.Set(n, v)
	outputs.Deliver.Emit(n, v)
}

// forward sends the value to every neighbour but except, and waits for
// their acknowledgements.
func (a *Flood) forward(n *core.Node, except core.NodeID) {
	for _, nb := range n.Neighbors() {
		if nb != except {
			n.Send(nb, Msg{Value: value.Get(n)})
			pending.Get(n)[nb] = true
		}
	}
	if len(pending.Get(n)) > 0 {
		retry.Every(n, a.Retry)
	}
}

// campaign compares two retransmission intervals: 11, longer than the
// longest round trip (lesson 5), and 4, shorter.
func campaign() experiment.Campaign {
	failure := experiment.Faultloads("failure",
		experiment.Option("loss", func(s experiment.Scenario, net faults.Net) faults.Faultload {
			return faults.Lossy(network.Bernoulli{P: 0.1})
		}),
		experiment.Option("crash", func(s experiment.Scenario, net faults.Net) faults.Faultload {
			return faults.Failures(&core.FailureConfig{
				NodeFailureRate:    0.25,
				FirstFailureAfter:  1,
				FailureDurationMin: 5,
				FailureDurationMax: 20,
			})
		}),
	)
	return experiment.Campaign{
		Name: "lesson13",
		Seed: 1,
		Parameters: []experiment.Parameter{
			failure,
			experiment.Ints("n", 12),
			experiment.Ints("retry", 4, 11),
		},
		Network: experiment.Network{Size: "n", Topology: experiment.Ring},
		Algorithm: experiment.AlgorithmFunc(func(s experiment.Scenario) core.Algorithm {
			return &Flood{Initiator: "N0", Value: "hello", Retry: int64(s.Int("retry"))}
		}),
		Faults: failure,
		Sim: experiment.Sim{
			Delay:   func() core.DelayModel { return &core.SeededDelay{Min: 1, Max: 5} },
			MaxTime: 1000,
		},
		Measures: []experiment.Measure{
			metrics.Validity("hello"),
			metrics.Latency(1),
			experiment.ProportionOf("on_time", onTime),
			experiment.Messages(),
		},
		Replications: experiment.Replications{Min: 200},
		Analyses: []experiment.Analysis{
			experiment.Paired{Measure: "on_time", Parameter: "retry", A: 4, B: 11},
			experiment.Paired{Measure: "latency_100", Parameter: "retry", A: 4, B: 11},
			experiment.Paired{Measure: "messages", Parameter: "retry", A: 4, B: 11},
		},
	}
}

// onTime: every correct node delivered by t=20.
func onTime(r experiment.Run) bool {
	t, done := metrics.DeliveryLatency(r.Sim, r.Nodes, 1)
	return done && t <= 20
}

func main() {
	c := campaign()
	res, err := c.Run(experiment.Options{Out: "results/lesson13"})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	res.Print(os.Stdout)
}
