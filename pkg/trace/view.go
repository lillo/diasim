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
	// Node keeps the steps that involve this node: its own events, and the
	// messages it sends or receives.
	Node core.NodeID
	// Msg keeps the history of one message: its send, its scheduling and its
	// delivery or drop.
	Msg core.MsgID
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
	node    core.NodeID // the node of the event ("" for the simulator)
	event   int64
	records []core.Record
}

// Steps groups a trace by step: each node event (a start, a delivery, a
// timer) with the records it caused, and the simulator's own records
// (failures, recoveries) on their own. Steps are ordered by time, then the
// simulator's before the nodes', then by node and event: the same order for
// the same execution in both engines.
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
		if (a.node == "") != (b.node == "") {
			return a.node == ""
		}
		if a.node != b.node {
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

func (f Filter) involves(r core.Record) bool {
	if f.Node != "" && r.Node != f.Node && r.From != f.Node && r.To != f.Node {
		return false
	}
	if f.Msg.From != "" && r.MsgID() != f.Msg {
		return false
	}
	return true
}

func (f Filter) inWindow(t int64) bool {
	return t >= f.From && (f.To == 0 || t <= f.To)
}

// WriteSteps prints a trace grouped by step, for people:
//
//	t=0    A    start
//	              send A#1 → B  FLOOD(42)  arrives t=2
//	t=2    B    ← A#1 from A  FLOOD(42)
//	t=3    C    ✗ CRASH
func WriteSteps(w io.Writer, recs []core.Record, f Filter) error {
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
		lines := describeStep(s, f)
		if len(lines) == 0 {
			continue
		}
		node := s[0].Node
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
func describeStep(s []core.Record, f Filter) []string {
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
		if f.Msg.From != "" && i > 0 && r.MsgID() != f.Msg {
			continue
		}
		if l := describe(r, sched); l != "" {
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

func describe(r core.Record, sched map[core.MsgID]core.Record) string {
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
		return fmt.Sprintf("link %s→%s fails", r.From, r.To)
	case core.KindLinkRecover:
		return fmt.Sprintf("link %s→%s recovers", r.From, r.To)
	case core.KindMsgDeliver:
		return fmt.Sprintf("← %s from %s  %v%s", r.MsgID(), r.From, r.Payload, paren(r.Text))
	case core.KindMsgDrop:
		if sendTimeDrop(r) {
			return "" // shown on the send line
		}
		return fmt.Sprintf("✗ %s from %s dropped: %s", r.MsgID(), r.From, r.Text)
	case core.KindMsgSend:
		line := fmt.Sprintf("send %s → %s  %v", r.MsgID(), r.To, r.Payload)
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
		return fmt.Sprintf("⚠ adversary sends to %s  %v", r.To, r.Payload)
	case core.KindPayloadMutated:
		return fmt.Sprintf("⚠ payload of %s %s", r.MsgID(), r.Text)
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
		return fmt.Sprintf("output %s = %v", name, r.Payload)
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
		if r.Node != "" {
			return fmt.Sprintf("scheduled: %s %s at t=%d", what, r.Node, r.At)
		}
		return fmt.Sprintf("scheduled: %s %s→%s at t=%d", what, r.From, r.To, r.At)
	case core.KindDivergence:
		return "⚠ DIVERGENCE: " + r.Text
	case core.KindNodeRelease:
		return "↺ released by the adversary (clean restart)"
	case core.KindNodeSlow:
		return "⚠ slowed down by the adversary: " + r.Text
	case core.KindAdvInject:
		return fmt.Sprintf("⚠ adversary sends %s → %s  %v  arrives t=%d%s", r.From, r.To, r.Payload, r.At, paren(r.Text))
	case core.KindAdvReplay:
		return fmt.Sprintf("⚠ adversary replays %s to %s  arrives t=%d", r.MsgID(), r.To, r.At)
	case core.KindAdvFate:
		return fmt.Sprintf("⚠ adversary: %s %s", r.MsgID(), r.Text)
	case core.KindAdvLearn:
		return "adversary learns " + r.Text
	case core.KindAdvRefused:
		return "✗ adversary refused: " + r.Text
	}
	return strings.TrimSpace(r.Kind.String() + " " + r.Details())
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
