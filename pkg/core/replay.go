package core

import (
	"fmt"
	"runtime/debug"
)

// The decision record. Every choice the simulator makes
// that the algorithm does not — the delay of each message, the schedule of
// failures, which nodes are Byzantine — is in the trace: the delays in the
// MSG_SCHED records, keyed by link and position on the link, the failures
// in SCHEDULE records, the Byzantine nodes in NODE_BYZANTINE records.
//
// DecisionsFrom extracts them from a trace (in memory, or read back from a
// JSON Lines file), and SimConfig.Replay makes a run take its decisions from
// there instead of from the random generator. The run is then the recorded
// one even with another seed, another delay model, or a version of the code
// that consumes random numbers differently — as long as the algorithm sends
// the same messages. When it does not, the run stops and reports the
// divergence instead of silently becoming another execution.
//
// Not yet replayed: the choices of the Byzantine adversary, which still
// draws from the random generator.

// LinkMsg identifies a message by its link and its position on the link:
// the K-th message sent on From→To.
type LinkMsg struct {
	// From and To are the ends of the link.
	From, To NodeID
	// K is the message's position on the link (from 1).
	K int64
}

// RecordedDelay is the delay a message got, and its payload as text (to
// check that the replayed run sends the same message).
type RecordedDelay struct {
	// Delay is the delay the message got.
	Delay int64
	// Payload is the payload as text.
	Payload string
}

// ScheduledFailure is a failure or recovery the simulator scheduled at the
// start of the run.
type ScheduledFailure struct {
	// Time is when it happens.
	Time int64
	Kind string // NODE_CRASH, NODE_RECOVER, LINK_FAIL, LINK_RECOVER
	// Node is the node that crashes or recovers.
	Node NodeID
	// From and To are the ends of the link that fails or recovers.
	From, To NodeID
}

// Decisions are the simulator's choices in a run.
type Decisions struct {
	// Nodes are the nodes of the recorded run: a replay must have the same
	// (names, in the same order).
	Nodes Nodes
	// Seed and Replication of the recorded run: a replay derives the
	// algorithms' own random streams (Node.Rand) from them, so that
	// randomized algorithms make the same choices.
	Seed int64
	// Replication is the replication of the recorded run.
	Replication int
	// Delays are the delays of the messages, by link and position.
	Delays map[LinkMsg]RecordedDelay
	// Schedule are the failures and recoveries, in the recorded order.
	Schedule []ScheduledFailure
	// Byzantine are the Byzantine nodes.
	Byzantine []NodeID
}

// DecisionsFrom extracts the decisions from the trace of a run.
func DecisionsFrom(recs []Record) (*Decisions, error) {
	d := &Decisions{Delays: make(map[LinkMsg]RecordedDelay)}
	for i, r := range recs {
		switch r.Kind {
		case KindMsgSched:
			if r.Link == 0 {
				return nil, fmt.Errorf("record %d: MSG_SCHED without link position (trace from an older version?)", i+1)
			}
			d.Delays[LinkMsg{r.From, r.To, r.Link}] = RecordedDelay{Delay: r.At - r.Time, Payload: d.Nodes.Sprint(r.Payload)}
		case KindSchedule:
			d.Schedule = append(d.Schedule, ScheduledFailure{Time: r.At, Kind: r.Name, Node: r.Node, From: r.From, To: r.To})
		case KindNodeByzantine:
			d.Byzantine = append(d.Byzantine, r.Node)
		case KindRun:
			d.Seed, d.Replication = r.Link, int(r.Count)
			ns, ok := r.Payload.(Nodes)
			if !ok {
				return nil, fmt.Errorf("record %d: RUN without the nodes of the run (trace from an older version?)", i+1)
			}
			d.Nodes = ns
		}
	}
	return d, nil
}

// replayer serves the recorded delays to the commit phase.
type replayer struct {
	d        *Decisions
	used     int64  // recorded messages sent so far
	diverged bool   // the run has diverged
	why      string // the first divergence
}

// delay returns the recorded delay of the K-th message on from→to, or why
// the replayed run diverges from the recorded one.
func (rp *replayer) delay(from, to NodeID, k int64, payload any) (int64, string) {
	rec, ok := rp.d.Delays[LinkMsg{from, to, k}]
	if !ok {
		return 0, fmt.Sprintf("message %d on %s→%s was not sent in the recorded run", k, rp.d.Nodes.Name(from), rp.d.Nodes.Name(to))
	}
	if p := rp.d.Nodes.Sprint(payload); p != rec.Payload {
		return 0, fmt.Sprintf("message %d on %s→%s has payload %s, recorded %s", k, rp.d.Nodes.Name(from), rp.d.Nodes.Name(to), p, rec.Payload)
	}
	rp.used++
	return rec.Delay, ""
}

// diverge records the first divergence; it reports whether this one is it.
func (rp *replayer) diverge(why string) bool {
	rp.diverged = true
	if rp.why != "" {
		return false
	}
	rp.why = why
	return true
}

// finish checks, at the end of a run that did not diverge, that every
// recorded message was sent.
func (rp *replayer) finish() string {
	if rp.diverged {
		return ""
	}
	if missing := int64(len(rp.d.Delays)) - rp.used; missing > 0 {
		why := fmt.Sprintf("%d messages of the recorded run were never sent", missing)
		rp.diverge(why)
		return why
	}
	return ""
}

// Divergence says how a replayed run (SimConfig.Replay) diverged from the
// recorded one; "" if it did not, or if the run is not a replay.
func (s *Simulator) Divergence() string {
	if s.replay == nil {
		return ""
	}
	return s.replay.why
}

// runHeader describes the run in the trace: what is needed to reproduce it.
func (s *Simulator) runHeader() string {
	h := fmt.Sprintf("seed=%d nodes=%d delay=%s", s.cfg.Seed, s.cfg.Nodes.Len(), describeDelay(s.cfg.Delay))
	if s.cfg.Replication != 0 {
		h += fmt.Sprintf(" replication=%d", s.cfg.Replication)
	}
	if s.cfg.MaxTime > 0 {
		h += fmt.Sprintf(" maxTime=%d", s.cfg.MaxTime)
	}
	if s.replay != nil {
		h += " replay"
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, kv := range info.Settings {
			if kv.Key == "vcs.revision" {
				h += " commit=" + kv.Value
			}
		}
	}
	return h
}

func describeDelay(d DelayModel) string {
	switch d := d.(type) {
	case *FixedDelay:
		return fmt.Sprintf("FixedDelay{%d,%d}=%d", d.Min, d.Max, d.value)
	case *PerLinkDelay:
		return fmt.Sprintf("PerLinkDelay{%d,%d}", d.Min, d.Max)
	case *SeededDelay:
		return fmt.Sprintf("SeededDelay{%d,%d}", d.Min, d.Max)
	}
	return fmt.Sprintf("%T", d)
}

// endReplay checks, at the end of a replayed run, that every recorded
// message was sent.
func (s *Simulator) endReplay() {
	if s.replay == nil {
		return
	}
	if why := s.replay.finish(); why != "" {
		s.log.divergence(cause{node: NoNode}, s.time, why)
	}
}
