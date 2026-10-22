package core

import (
	"fmt"
	"slices"
	"sort"
)

// Outage is a period in which a node is crashed, or a directed link has
// failed: Node for a node, Link for a link. It starts at At and ends at
// Until, when the node recovers (a clean restart) or the link works again;
// Until 0 means never (a permanent crash or failure).
//
//	core.Outage{Node: n2, At: 1, Until: 10}                          // n2 down from 1 to 10
//	core.Outage{Node: n5, At: 5}                                     // n5 down permanently
//	core.Outage{Link: &core.Link{From: n0, To: n1}, At: 3, Until: 8} // the link n0→n1
type Outage struct {
	// Node is the node that crashes (set either Node or Link).
	Node NodeID
	// Link, if set, is the link that fails.
	Link *Link
	// At is when the node or the link goes down.
	At int64
	// Until is when it comes back (0: never).
	Until int64
}

// Link is a directed link.
type Link struct {
	// From is the node that sends on the link.
	From NodeID
	// To is the node that receives.
	To NodeID
}

// FailureModel decides the outages of a run (SimConfig.Failures). The
// simulator calls Outages once, before the run, with the nodes, the
// topology and the run's failure stream, from which a random model draws
// its choices. A node or link with overlapping outages is down for their
// union.
type FailureModel interface {
	// Outages returns the outages of the run, drawing from rng.
	Outages(nodes []NodeID, topo TopologyReader, rng *Rand) []Outage
}

// Schedule is the failure model of the given outages, for targeted runs. A
// node can appear in several outages, to crash and recover several times:
//
//	n2 := nodes.ID("N2")
//	cfg.Failures = core.Schedule{
//		{Node: n2, At: 1, Until: 10},
//		{Node: n2, At: 30, Until: 40},
//	}
type Schedule []Outage

// Outages returns the schedule itself.
func (s Schedule) Outages([]NodeID, TopologyReader, *Rand) []Outage { return s }

// FailureConfig is the failure model that draws crashes and link failures
// at random: a fraction of the nodes and of the directed links fail once.
// Each failure starts at FirstFailureAfter plus a random 1..10 and lasts a
// random duration in [FailureDurationMin, FailureDurationMax], after which
// the node recovers (a clean restart) or the link works again.
type FailureConfig struct {
	// NodeFailureRate is the fraction of the nodes that crash (once).
	NodeFailureRate float64
	// LinkFailureRate is the fraction of the directed links that fail
	// (once).
	LinkFailureRate float64
	// FailureDurationMin and FailureDurationMax bound how long a failure
	// lasts (at least 1).
	FailureDurationMin, FailureDurationMax int64
	// FirstFailureAfter is the earliest time of a failure (at least 1).
	FirstFailureAfter int64
}

// Outages draws the failures.
func (fc *FailureConfig) Outages(nodes []NodeID, topo TopologyReader, rng *Rand) []Outage {
	firstAt := fc.FirstFailureAfter
	if firstAt < 1 {
		firstAt = 1
	}
	durMin := fc.FailureDurationMin
	if durMin < 1 {
		durMin = 1
	}
	durMax := fc.FailureDurationMax
	if durMax < durMin {
		durMax = durMin
	}
	randDuration := func() int64 {
		if durMax == durMin {
			return durMin
		}
		return durMin + rng.Int64N(durMax-durMin+1)
	}

	var out []Outage
	if fc.NodeFailureRate > 0 {
		ids := make([]NodeID, len(nodes))
		copy(ids, nodes)
		slices.Sort(ids)
		rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })

		count := int(float64(len(ids)) * fc.NodeFailureRate)
		for _, id := range ids[:count] {
			at := firstAt + rng.Int64N(10) + 1
			out = append(out, Outage{Node: id, At: at, Until: at + randDuration()})
		}
	}

	if fc.LinkFailureRate > 0 {
		type edge struct{ from, to NodeID }
		var edges []edge
		for _, from := range nodes {
			for to := range neighbors(topo, from) {
				edges = append(edges, edge{from, to})
			}
		}
		sort.Slice(edges, func(i, j int) bool {
			if edges[i].from != edges[j].from {
				return edges[i].from < edges[j].from
			}
			return edges[i].to < edges[j].to
		})
		rng.Shuffle(len(edges), func(i, j int) { edges[i], edges[j] = edges[j], edges[i] })

		count := int(float64(len(edges)) * fc.LinkFailureRate)
		for _, e := range edges[:count] {
			at := firstAt + rng.Int64N(10) + 1
			out = append(out, Outage{Link: &Link{From: e.from, To: e.to}, At: at, Until: at + randDuration()})
		}
	}
	return out
}

// scheduleOutages queues the crashes and recoveries of the failure model,
// in the order of its outages; the outages of the same node or link are
// merged first, so that it goes down and comes back once per period.
func (s *Simulator) scheduleOutages(m FailureModel) {
	outages := m.Outages(s.cfg.Nodes.All(), s.cfg.Topology, s.rs.rand(streamFailures, ""))
	if err := configError(checkOutages(s.cfg.Nodes, outages)); err != nil {
		panic(fmt.Errorf("%w (from the failure model %T)", err, m))
	}
	for _, o := range mergeOutages(outages) {
		down, up := evCrash, evNodeRecover
		node, from, to := o.Node, NoNode, NoNode
		if o.Link != nil {
			down, up = evLinkFail, evLinkRecover
			node, from, to = NoNode, o.Link.From, o.Link.To
		}
		s.scheduleFailure(failureEvent(o.At, down, node, from, to))
		if o.Until != 0 {
			s.scheduleFailure(failureEvent(o.Until, up, node, from, to))
		}
	}
}

// failureEvent is the event of a crash or recovery of node, or of a failure
// or recovery of the link from→to.
func failureEvent(t int64, typ eventType, node, from, to NodeID) *event {
	e := &event{Time: t, Type: typ, NodeID: node}
	if from != NoNode || to != NoNode {
		e.extra = &eventExtra{linkFrom: from, linkTo: to}
	}
	return e
}

// mergeOutages checks the outages and merges those of the same node or
// link that overlap or touch. The result lists the nodes and links in the
// order of their first outage, and the outages of each in time order.
func mergeOutages(outages []Outage) []Outage {
	type unit struct {
		link     bool
		node     NodeID
		from, to NodeID
	}
	var order []unit
	byUnit := map[unit][]Outage{}
	for _, o := range outages {
		u := unit{node: o.Node}
		if o.Link != nil {
			u = unit{link: true, from: o.Link.From, to: o.Link.To}
		}
		if _, seen := byUnit[u]; !seen {
			order = append(order, u)
		}
		byUnit[u] = append(byUnit[u], o)
	}
	var out []Outage
	for _, u := range order {
		os := byUnit[u]
		if len(os) == 1 {
			out = append(out, os[0])
			continue
		}
		sort.SliceStable(os, func(i, j int) bool { return os[i].At < os[j].At })
		cur := os[0]
		for _, o := range os[1:] {
			switch {
			case cur.Until == 0: // down permanently: nothing after matters
			case o.At <= cur.Until: // overlaps or touches: extend
				if o.Until == 0 || o.Until > cur.Until {
					cur.Until = o.Until
				}
			default:
				out = append(out, cur)
				cur = o
			}
		}
		out = append(out, cur)
	}
	return out
}

// check reports an outage without a node or a link, or that ends before it
// starts.
func (o Outage) check() error {
	switch {
	case (o.Link == nil) == (o.Node == NoNode):
		return fmt.Errorf("outage %+v: give either Node or Link", o)
	case o.Link != nil && (o.Link.From == NoNode || o.Link.To == NoNode):
		return fmt.Errorf("outage %+v: a link needs both From and To", o)
	case o.At < 0:
		return fmt.Errorf("outage %+v: At is negative", o)
	case o.Until != 0 && o.Until <= o.At:
		return fmt.Errorf("outage %+v: Until must be after At (or 0, permanently)", o)
	}
	return nil
}
