package trace

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/lillo/diasim/pkg/core"
)

// Filter selects the part of a trace to display. Zero fields select
// everything.
type Filter struct {
	// Node keeps the steps that involve this node, by name: its own events,
	// and the messages it sends or receives.
	Node string
	// Msg keeps the history of one message, given as sender#position (N3#7):
	// its send, its scheduling and its delivery or drop.
	Msg string
	// From and To keep the steps in the time window [From, To] (To = 0: no
	// upper bound).
	From, To int64
	// MinLevel hides records below this level.
	MinLevel core.Level
}

// step is a node event and everything it caused, or one record of the
// simulator itself.
type step struct {
	time    int64
	node    core.NodeID // the node of the event (NoNode for the simulator)
	event   int64
	records []core.Record
}

// Steps groups a trace by step: each node event (a start, a delivery, a
// timer) with the records it caused, and the simulator's own records
// (failures, recoveries) on their own. Steps are ordered by time, then the
// simulator's before the nodes', then by node and event.
func Steps(recs []core.Record) [][]core.Record {
	byCause := map[[2]any]*step{}
	var steps []*step
	for _, r := range recs {
		if r.Event == 0 {
			steps = append(steps, &step{time: r.Time, records: []core.Record{r}})
			continue
		}
		k := [2]any{r.Node, r.Event}
		s, ok := byCause[k]
		if !ok {
			s = &step{time: r.Time, node: r.Node, event: r.Event}
			byCause[k] = s
			steps = append(steps, s)
		}
		s.records = append(s.records, r)
	}
	sort.SliceStable(steps, func(i, j int) bool {
		a, b := steps[i], steps[j]
		if a.time != b.time {
			return a.time < b.time
		}
		if a.node != b.node { // the simulator (NoNode) first
			return a.node < b.node
		}
		return a.event < b.event
	})
	out := make([][]core.Record, len(steps))
	for i, s := range steps {
		out[i] = s.records
	}
	return out
}

// filter is a Filter with the node and the message resolved to IDs.
type filter struct {
	Filter
	node    core.NodeID // NoNode: any
	msg     core.MsgID  // Seq 0: any
	hasNode bool
}

// resolve finds the node and the message of the filter among the nodes of
// the trace.
func (f Filter) resolve(ns core.Nodes) (filter, error) {
	out := filter{Filter: f, node: core.NoNode}
	if f.Node != "" {
		id, ok := ns.Lookup(f.Node)
		if !ok {
			return out, fmt.Errorf("trace: no node %q in the trace", f.Node)
		}
		out.node, out.hasNode = id, true
	}
	if f.Msg != "" {
		m, err := ParseMsg(ns, f.Msg)
		if err != nil {
			return out, err
		}
		out.msg = m
	}
	return out, nil
}

// ParseMsg reads a message given as sender#position, e.g. N3#7, among the
// nodes ns.
func ParseMsg(ns core.Nodes, s string) (core.MsgID, error) {
	i := strings.LastIndex(s, "#")
	if i <= 0 {
		return core.MsgID{}, fmt.Errorf("trace: message %q: want sender#position, e.g. N3#7", s)
	}
	var seq int64
	if _, err := fmt.Sscanf(s[i+1:], "%d", &seq); err != nil || seq == 0 {
		return core.MsgID{}, fmt.Errorf("trace: message %q: bad position", s)
	}
	from, ok := ns.Lookup(s[:i])
	if !ok {
		return core.MsgID{}, fmt.Errorf("trace: message %q: no node %q in the trace", s, s[:i])
	}
	return core.MsgID{From: from, Seq: seq}, nil
}

// Nodes returns the nodes of a trace, from its RUN record (empty if there
// is none).
func Nodes(recs []core.Record) core.Nodes {
	for _, r := range recs {
		if ns, ok := r.Payload.(core.Nodes); ok && r.Kind == core.KindRun {
			return ns
		}
	}
	return core.Nodes{}
}

func (f filter) involves(r core.Record) bool {
	if f.hasNode && r.Node != f.node && r.From != f.node && r.To != f.node {
		return false
	}
	if f.msg.Seq != 0 && r.MsgID() != f.msg {
		return false
	}
	return true
}

func (f filter) inWindow(t int64) bool {
	return t >= f.From && (f.To == 0 || t <= f.To)
}

// WriteSteps prints a trace grouped by step, for people:
//
//	t=0    A    start
//	              send A#1 → B  FLOOD(42)  arrives t=2
//	t=2    B    ← A#1 from A  FLOOD(42)
//	t=3    C    ✗ CRASH
func WriteSteps(w io.Writer, recs []core.Record, flt Filter) error {
	ns := Nodes(recs)
	f, err := flt.resolve(ns)
	if err != nil {
		return err
	}
	for _, s := range Steps(recs) {
		if !f.inWindow(s[0].Time) {
			continue
		}
		keep := false
		for _, r := range s {
			if f.involves(r) {
				keep = true
				break
			}
		}
		if !keep {
			continue
		}
		lines := describeStep(ns, s, f)
		if len(lines) == 0 {
			continue
		}
		node := ""
		if s[0].Node != core.NoNode {
			node = ns.Name(s[0].Node)
		}
		if _, err := fmt.Fprintf(w, "t=%-5d %-5s %s\n", s[0].Time, node, lines[0]); err != nil {
			return err
		}
		for _, l := range lines[1:] {
			if _, err := fmt.Fprintf(w, "%-13s %s\n", "", l); err != nil {
				return err
			}
		}
	}
	return nil
}

// describeStep renders the records of a step, the first line being the
// event itself. With a message filter only that message's lines are kept.
func describeStep(ns core.Nodes, s []core.Record, f filter) []string {
	var lines []string
	sched := map[core.MsgID]core.Record{} // MSG_SCHED and send-time drops, merged into the send line
	for _, r := range s {
		if r.Kind == core.KindMsgSched || sendTimeDrop(r) {
			sched[r.MsgID()] = r
		}
	}
	for i, r := range s {
		if r.Level < f.MinLevel {
			continue
		}
		if f.msg.Seq != 0 && i > 0 && r.MsgID() != f.msg {
			continue
		}
		if l := describe(ns, r, sched); l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

// sendTimeDrop: a message dropped when sent (the sender's event), not at
// its destination.
func sendTimeDrop(r core.Record) bool {
	return r.Kind == core.KindMsgDrop && r.Node == r.From && r.Event > 0
}

func describe(ns core.Nodes, r core.Record, sched map[core.MsgID]core.Record) string {
	switch r.Kind {
	case core.KindSimStart:
		return fmt.Sprintf("simulation starts (%d nodes)", r.Count)
	case core.KindSimEnd:
		return fmt.Sprintf("simulation ends (%d steps)", r.Count)
	case core.KindNodeStart:
		return "start"
	case core.KindNodeCrash:
		return "✗ CRASH"
	case core.KindNodeRecover:
		return "↺ RECOVER (clean restart)"
	case core.KindNodeByzantine:
		return "is Byzantine"
	case core.KindLinkFail:
		return fmt.Sprintf("link %s→%s fails", ns.Name(r.From), ns.Name(r.To))
	case core.KindLinkRecover:
		return fmt.Sprintf("link %s→%s recovers", ns.Name(r.From), ns.Name(r.To))
	case core.KindMsgDeliver:
		return fmt.Sprintf("← %s from %s  %v%s", ns.Msg(r.MsgID()), ns.Name(r.From), ns.Sprint(r.Payload), paren(r.Text))
	case core.KindMsgDrop:
		if sendTimeDrop(r) {
			return "" // shown on the send line
		}
		return fmt.Sprintf("✗ %s from %s dropped: %s", ns.Msg(r.MsgID()), ns.Name(r.From), r.Text)
	case core.KindMsgSend:
		line := fmt.Sprintf("send %s → %s  %v", ns.Msg(r.MsgID()), ns.Name(r.To), ns.Sprint(r.Payload))
		if s, ok := sched[r.MsgID()]; ok {
			if s.Kind == core.KindMsgSched {
				line += fmt.Sprintf("  arrives t=%d", s.At)
			} else {
				line += "  ✗ dropped: " + s.Text
			}
		}
		return line
	case core.KindMsgSched:
		return ""
	case core.KindByzSend:
		return fmt.Sprintf("⚠ adversary sends to %s  %v", ns.Name(r.To), ns.Sprint(r.Payload))
	case core.KindPayloadMutated:
		return fmt.Sprintf("⚠ payload of %s %s", ns.Msg(r.MsgID()), r.Text)
	case core.KindTimerSet:
		return fmt.Sprintf("%s set, fires t=%d", timerName(r.Name), r.At)
	case core.KindTimerFire:
		return timerName(r.Name) + " fires"
	case core.KindTimerDiscard:
		return fmt.Sprintf("✗ %s discarded: %s", timerName(r.Name), r.Text)
	case core.KindOutput:
		name := r.Name
		if r.Text != "" {
			name += "[" + r.Text + "]"
		}
		return fmt.Sprintf("output %s = %v", name, ns.Sprint(r.Payload))
	case core.KindNote:
		return "note: " + r.Text
	case core.KindViolation:
		return "⚠ violation: " + r.Text
	case core.KindStopRequest:
		return "requests the end of the run"
	case core.KindMark:
		return "── " + r.Name + " ──"
	case core.KindRun:
		return "run: " + r.Text
	case core.KindSchedule:
		what := map[string]string{"NODE_CRASH": "crash of", "NODE_RECOVER": "recovery of",
			"LINK_FAIL": "failure of link", "LINK_RECOVER": "recovery of link"}[r.Name]
		if r.Node != core.NoNode {
			return fmt.Sprintf("scheduled: %s %s at t=%d", what, ns.Name(r.Node), r.At)
		}
		return fmt.Sprintf("scheduled: %s %s→%s at t=%d", what, ns.Name(r.From), ns.Name(r.To), r.At)
	case core.KindDivergence:
		return "⚠ DIVERGENCE: " + r.Text
	case core.KindNodeRelease:
		return "↺ released by the adversary (clean restart)"
	case core.KindNodeSlow:
		return "⚠ slowed down by the adversary: " + r.Text
	case core.KindAdvInject:
		return fmt.Sprintf("⚠ adversary sends %s → %s  %v  arrives t=%d%s", ns.Name(r.From), ns.Name(r.To), ns.Sprint(r.Payload), r.At, paren(r.Text))
	case core.KindAdvReplay:
		return fmt.Sprintf("⚠ adversary replays %s to %s  arrives t=%d", ns.Msg(r.MsgID()), ns.Name(r.To), r.At)
	case core.KindAdvFate:
		return fmt.Sprintf("⚠ adversary: %s %s", ns.Msg(r.MsgID()), r.Text)
	case core.KindAdvLearn:
		return "adversary learns " + r.Text
	case core.KindAdvRefused:
		return "✗ adversary refused: " + r.Text
	}
	return strings.TrimSpace(r.Kind.String() + " " + r.Details(ns))
}

func timerName(t string) string {
	if t == "" {
		return "timer"
	}
	return "timer " + t
}

func paren(s string) string {
	if s == "" {
		return ""
	}
	return "  (" + s + ")"
}
