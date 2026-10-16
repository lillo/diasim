// Lesson 15 of the tutorial (docs/tutorial/15-comparing-variants.md): the
// reliable flooding of lesson 6 with two retransmission intervals, compared
// on the same runs.
package main

import (
	"fmt"
	"os"

	"diasim/pkg/core"
	"diasim/pkg/experiment"
	"diasim/pkg/metrics"
	"diasim/pkg/network"
	"diasim/pkg/outputs"
	"diasim/pkg/topology"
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
	return experiment.Campaign{
		Name: "lesson15",
		Seed: 1,
		Parameters: []experiment.Parameter{
			experiment.Strings("failure", "loss", "crash"),
			experiment.Ints("n", 12),
			experiment.Ints("retry", 4, 11),
		},
		Build: run,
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

// run is the run of a scenario: flooding with the interval of the
// scenario, on a ring, under losses or random crashes.
func run(s experiment.Scenario) core.SimConfig {
	ids := core.IDs("N", s.Int("n"))
	cfg := core.SimConfig{
		Nodes:     ids,
		Topology:  topology.Ring(ids),
		Algorithm: &Flood{Initiator: "N0", Value: "hello", Retry: int64(s.Int("retry"))},
		Delay:     &core.SeededDelay{Min: 1, Max: 5},
		MaxTime:   1000,
	}
	switch fl := s.String("failure"); fl {
	case "loss":
		cfg.Loss = network.Bernoulli{P: 0.1}
	case "crash":
		cfg.Failures = &core.FailureConfig{
			NodeFailureRate:    0.25,
			FirstFailureAfter:  1,
			FailureDurationMin: 5,
			FailureDurationMax: 20,
		}
	default:
		panic("unknown failure " + fl)
	}
	return cfg
}

// onTime: every correct node delivered by t=20.
func onTime(r experiment.Run) bool {
	t, done := metrics.DeliveryLatency(r.Sim, r.Nodes, 1)
	return done && t <= 20
}

// pairs prints, for the first k replications under a failure, whether each
// variant met the deadline, and then counts the four cases over all the
// replications.
func pairs(res *experiment.Results, failure string, k int) {
	met := map[int]map[int]bool{4: {}, 11: {}} // retry -> replica -> on time
	for _, r := range res.Runs {
		m := met[r.Scenario.Int("retry")] // nil for any other value of retry
		if m != nil && r.Scenario.String("failure") == failure {
			m[r.Replica] = r.Obs["on_time"].Value == 1
		}
	}
	yesno := map[bool]string{true: "yes", false: "no"}
	fmt.Println("replication  retry=4  retry=11")
	for i := 0; i < k; i++ {
		a, b := met[4][i], met[11][i]
		mark := ""
		if a != b {
			mark = "  <- they differ"
		}
		fmt.Printf("%11d  %7s  %8s%s\n", i, yesno[a], yesno[b], mark)
	}
	var both, neither, only4, only11 int
	for i := range met[4] {
		switch a, b := met[4][i], met[11][i]; {
		case a && b:
			both++
		case !a && !b:
			neither++
		case a:
			only4++
		default:
			only11++
		}
	}
	fmt.Printf("\nall %d pairs: both on time %d, neither %d, only retry=4 %d, only retry=11 %d\n",
		len(met[4]), both, neither, only4, only11)
}

func main() {
	c := campaign()
	res, err := c.Run(experiment.Options{Out: "results/lesson15"})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	res.Print(os.Stdout)

	fmt.Println("\n## On time, pair by pair, under crashes")
	pairs(res, "crash", 20)
}
