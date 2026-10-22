package core

import (
	"fmt"
	"io"
	"iter"
	"strings"
)

// The trace of a run is a sequence of typed records. A record is formatted
// as text only when it is printed (LogOutput) or converted to a LogEntry, so
// recording costs little when the trace is not printed; with
// SimConfig.DiscardTrace it is not even kept in memory, and the records go
// only to the sinks (SimConfig.Trace), e.g. a JSON Lines file
// (package trace).

// Level is the importance of a trace record; SimConfig.LogLevel selects
// which records are printed as text.
type Level int8

// The levels, from the most detailed.
const (
	// LevelDebug: every send, schedule and timer.
	LevelDebug Level = iota
	// LevelInfo: deliveries, outputs, failures, the start and end of the
	// run.
	LevelInfo
	// LevelWarn: drops, violations, the adversary's actions, divergences.
	LevelWarn
)

// String returns DEBUG, INFO or WARN.
func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelInfo:
		return "INFO"
	case LevelWarn:
		return "WARN"
	default:
		return "UNKNOWN"
	}
}

// Kind is the type of a trace record.
type Kind uint8

const (
	KindUnknown        Kind = iota // the zero value, never recorded
	KindSimStart                   // the run starts; Count = number of nodes
	KindSimEnd                     // the run ends; Count = number of steps
	KindNodeStart                  // OnStart ran on Node
	KindNodeCrash                  // Node crashed
	KindNodeRecover                // Node recovered (clean restart; a start follows)
	KindNodeByzantine              // Node is Byzantine
	KindMsgSend                    // Node (= From) sends message Seq to To
	KindMsgSched                   // the message will be delivered At; Link = its position on From→To
	KindMsgDeliver                 // the message is delivered to To
	KindMsgDrop                    // the message is dropped; Text = reason
	KindPayloadMutated             // the message's payload was modified; Text = reason
	KindByzSend                    // the adversary makes Node send Payload to To
	KindTimerSet                   // Node sets timer Name ("" = anonymous), firing At
	KindTimerFire                  // the timer fires
	KindTimerDiscard               // the timer does not fire; Text = reason
	KindLinkFail                   // link From→To fails
	KindLinkRecover                // link From→To recovers
	KindOutput                     // Node emits Payload for output Name; Text = instance
	KindNote                       // Node's note; Text = the note
	KindViolation                  // Node breaks the semantics of an output; Text = what
	KindStopRequest                // Node requests the end of the run
	KindMark                       // a phase marker of the scenario; Name = label
	KindRun                        // the run's configuration (Text), the first record; Link = seed, Count = replication
	KindSchedule                   // a failure the simulator scheduled: Name = NODE_CRASH, ..., At = its time, Node or From/To
	KindDivergence                 // a replayed run diverges from the recorded one; Text = how
	KindNodeRelease                // the adversary releases Node, which restarts as a correct node
	KindNodeSlow                   // the adversary slows Node down; Text = how much, until when
	KindAdvInject                  // the adversary sends a message From→To itself; Text = forged or ""
	KindAdvReplay                  // the adversary delivers again a message it has seen
	KindAdvFate                    // the adversary changes the fate of a message in flight; Text = what
	KindAdvLearn                   // the adversary learns a payload; Text = the payload
	KindAdvRefused                 // an action of the adversary is not allowed; Text = why
	numKinds
)

var kindNames = [numKinds]string{
	"UNKNOWN", "SIM_START", "SIM_END", "NODE_START", "NODE_CRASH", "NODE_RECOVER",
	"NODE_BYZANTINE", "MSG_SEND", "MSG_SCHED", "MSG_DELIVER", "MSG_DROP",
	"PAYLOAD_MUTATED", "BYZ_SEND", "TIMER_SET", "TIMER_FIRE", "TIMER_DISCARD",
	"LINK_FAIL", "LINK_RECOVER", "OUTPUT", "NOTE", "VIOLATION", "STOP_REQUEST", "MARK",
	"RUN", "SCHEDULE", "DIVERGENCE", "NODE_RELEASE", "NODE_SLOW", "ADV_INJECT", "ADV_REPLAY",
	"ADV_FATE", "ADV_LEARN", "ADV_REFUSED",
}

// String returns the name of the kind as the text log prints it
// (MSG_DELIVER, NODE_CRASH, ...).
func (k Kind) String() string {
	if k < numKinds {
		return kindNames[k]
	}
	return "UNKNOWN"
}

// ParseKind returns the kind with the given name (KindUnknown if none).
func ParseKind(name string) Kind {
	for k, n := range kindNames {
		if n == name {
			return Kind(k)
		}
	}
	return KindUnknown
}

// MsgID identifies a message: its sender and its position among the
// messages that sender has sent (from 1).
type MsgID struct {
	// From is the sender.
	From NodeID
	// Seq is the message's position among those From has sent.
	Seq int64
}

// String formats the message as sender#position with the sender's ID,
// e.g. 3#7; Nodes.Msg prints it with the sender's name.
func (m MsgID) String() string {
	if m.Seq == 0 {
		return ""
	}
	return fmt.Sprintf("%d#%d", m.From, m.Seq)
}

// Record is one entry of the trace. It is compact (a run of a million nodes
// produces tens of millions of records): the meaning of the fields depends
// on Kind, as documented on the Kind constants.
type Record struct {
	// Time is when the record was produced.
	Time int64
	// Kind says what happened; the comments of the Kind constants say which
	// fields each kind sets.
	Kind Kind
	// Level is the record's importance.
	Level Level
	// Count is a number: the nodes at the start of the run, the steps at
	// its end, the replication (KindRun).
	Count int64
	// Node is the node the record is about: the node that handled the event
	// (and sent the messages, set the timers...), or for the simulator's own
	// records the node that crashed, recovered or is Byzantine.
	Node NodeID
	// Event is the position, among the events Node has handled (from 1), of
	// the event whose processing produced the record; 0 for the simulator's
	// own records (start and end of the run, failures, recoveries). Node and
	// Event group a delivery, a timer or a start with everything it caused.
	Event int64
	// From and To are the ends of a message or of a link.
	From, To NodeID
	// Seq is the message's position among the messages From has sent.
	Seq int64
	// Link is the message's position among those sent on From→To
	// (KindMsgSched): the key of its delay in the decision record.
	Link int64
	// At is a time the record refers to: when a message will be delivered,
	// when a timer will fire, when a scheduled failure happens.
	At int64
	// Payload is the content of a message or the value of an output.
	Payload any
	// Name is the name of a timer, of an output, the label of a mark.
	Name string
	// Text is the reason of a drop or a discard, the text of a note or a
	// violation, the instance of an output, why the run stopped (SIM_END).
	Text string
}

// MsgID returns the message of a message record.
func (r *Record) MsgID() MsgID {
	if r.Seq == 0 {
		return MsgID{}
	}
	return MsgID{From: r.From, Seq: r.Seq}
}

// Subject is the node the text log files the record under: the receiver of
// a dropped or mutated message, otherwise Node.
func (r *Record) Subject() NodeID {
	if r.Kind == KindMsgDrop || r.Kind == KindPayloadMutated {
		return r.To
	}
	return r.Node
}

// Details renders the variable part of the record as in the text log, with
// the nodes by name.
func (r *Record) Details(ns Nodes) string {
	switch r.Kind {
	case KindSimStart:
		return fmt.Sprintf("nodes=%d", r.Count)
	case KindSimEnd:
		if r.Text != "" {
			return fmt.Sprintf("steps=%d stopped: %s", r.Count, r.Text)
		}
		return fmt.Sprintf("steps=%d", r.Count)
	case KindNodeStart:
		return "node initialised"
	case KindNodeCrash:
		return "node crashed"
	case KindNodeRecover:
		return "node recovered"
	case KindNodeByzantine:
		return "node marked as Byzantine"
	case KindMsgSend:
		return fmt.Sprintf("to=%s payload=%v", ns.Name(r.To), ns.Sprint(r.Payload))
	case KindMsgSched:
		return fmt.Sprintf("to=%s deliverAt=%d payload=%v", ns.Name(r.To), r.At, ns.Sprint(r.Payload))
	case KindMsgDeliver:
		if r.Text != "" {
			return fmt.Sprintf("from=%s payload=%v (%s)", ns.Name(r.From), ns.Sprint(r.Payload), r.Text)
		}
		return fmt.Sprintf("from=%s payload=%v", ns.Name(r.From), ns.Sprint(r.Payload))
	case KindMsgDrop, KindPayloadMutated:
		return fmt.Sprintf("from=%s reason=%s", ns.Name(r.From), r.Text)
	case KindByzSend:
		return fmt.Sprintf("to=%s payload=%v (adversary-controlled)", ns.Name(r.To), ns.Sprint(r.Payload))
	case KindTimerSet:
		return fmt.Sprintf("fireAt=%d", r.At) + timerField(r.Name)
	case KindTimerFire:
		return strings.TrimPrefix(timerField(r.Name), " ")
	case KindTimerDiscard:
		return fmt.Sprintf("reason=%s", r.Text) + timerField(r.Name)
	case KindLinkFail:
		return fmt.Sprintf("link=%s->%s failed", ns.Name(r.From), ns.Name(r.To))
	case KindLinkRecover:
		return fmt.Sprintf("link=%s->%s recovered", ns.Name(r.From), ns.Name(r.To))
	case KindOutput:
		if r.Text != "" {
			return fmt.Sprintf("%s[%s]=%v", r.Name, r.Text, ns.Sprint(r.Payload))
		}
		return fmt.Sprintf("%s=%v", r.Name, ns.Sprint(r.Payload))
	case KindNote, KindViolation:
		return r.Text
	case KindStopRequest:
		return "stop requested"
	case KindMark:
		return r.Name
	case KindRun, KindDivergence, KindAdvLearn, KindAdvRefused, KindNodeSlow:
		return r.Text
	case KindNodeRelease:
		return "released by the adversary"
	case KindAdvInject, KindAdvReplay:
		d := fmt.Sprintf("from=%s to=%s deliverAt=%d payload=%v", ns.Name(r.From), ns.Name(r.To), r.At, ns.Sprint(r.Payload))
		if r.Text != "" {
			d += " (" + r.Text + ")"
		}
		return d
	case KindAdvFate:
		return fmt.Sprintf("message %s→%s: %s", ns.Name(r.From), ns.Name(r.To), r.Text)
	case KindSchedule:
		switch r.Name {
		case "LINK_FAIL", "LINK_RECOVER":
			return fmt.Sprintf("%s link=%s->%s at=%d", r.Name, ns.Name(r.From), ns.Name(r.To), r.At)
		}
		return fmt.Sprintf("%s node=%s at=%d", r.Name, ns.Name(r.Node), r.At)
	}
	return ""
}

func timerField(timer string) string {
	if timer == "" {
		return ""
	}
	return " timer=" + timer
}

// Entry converts the record to the text-log entry, with the nodes by name.
func (r *Record) Entry(ns Nodes) LogEntry {
	node := ""
	if id := r.Subject(); id != NoNode {
		node = ns.Name(id)
	}
	return LogEntry{Time: r.Time, Level: r.Level, Kind: r.Kind.String(), Node: node, Details: r.Details(ns)}
}

// LogEntry is a record rendered for the text log.
type LogEntry struct {
	// Time is the record's time.
	Time int64
	// Level is the record's level.
	Level Level
	// Kind is the name of the record's kind (MSG_DELIVER, ...).
	Kind string
	// Node is the name of the node the line is filed under ("" for the
	// simulator).
	Node string
	// Details is the rest of the record as text.
	Details string
}

// String formats the entry as a line of the text log.
func (e LogEntry) String() string {
	node := e.Node
	if node == "" {
		node = "SIMULATOR"
	}
	return fmt.Sprintf("t=%-4d %-5s %-14s %-10s %s",
		e.Time, e.Level, e.Kind, node, e.Details)
}

// A Sink receives every record of a run, in the order they are produced.
// Calls are serialized.
type Sink interface {
	// Emit receives a record. It must not keep the record's Payload for
	// later changes: payloads are the algorithm's values.
	Emit(r Record)
}

// Logger collects the trace of a run: it keeps the records in memory (unless
// SimConfig.DiscardTrace), prints those at or above the configured level to
// LogOutput, and passes every record to the sinks.
type Logger struct {
	nodes  Nodes // to print the records by name
	counts [numKinds]int64
	keep   bool
	store  recordStore
	out    io.Writer // nil: no text output
	level  Level
	sinks  []Sink
}

func newLogger(w io.Writer, minLevel Level, keep bool, sinks []Sink) *Logger {
	if w == io.Discard {
		w = nil
	}
	return &Logger{out: w, level: minLevel, keep: keep, sinks: sinks}
}

func (l *Logger) emit(r Record) {
	l.counts[r.Kind]++
	if l.keep {
		l.store.add(r)
	}
	if l.out != nil && r.Level >= l.level {
		fmt.Fprintln(l.out, r.Entry(l.nodes).String())
	}
	for _, s := range l.sinks {
		s.Emit(r)
	}
}

// Nodes returns the nodes of the run, to print its records by name.
func (l *Logger) Nodes() Nodes { return l.nodes }

// Count returns how many records of kind k the run produced so far, whether
// or not the trace is kept in memory: Count(KindMsgSend) is the number of
// messages sent.
func (l *Logger) Count(k Kind) int {
	if k >= numKinds {
		return 0
	}
	return int(l.counts[k])
}

// All yields the records kept in memory, in order, without copying them.
func (l *Logger) All() iter.Seq[Record] {
	return func(yield func(Record) bool) {
		for _, c := range l.store.chunks {
			for i := range c {
				if !yield(c[i]) {
					return
				}
			}
		}
	}
}

// Records returns a copy of the records kept in memory: for tests and small
// runs; All iterates without copying.
func (l *Logger) Records() []Record {
	out := make([]Record, 0, l.store.len())
	l.store.each(func(r *Record) { out = append(out, *r) })
	return out
}

// Entries returns the records kept in memory as text-log entries.
func (l *Logger) Entries() []LogEntry {
	out := make([]LogEntry, 0, l.store.len())
	l.store.each(func(r *Record) { out = append(out, r.Entry(l.nodes)) })
	return out
}

// recordStore keeps records in fixed-size chunks: unlike a growing slice it
// never copies the records nor leaves up to half of its capacity unused.
type recordStore struct {
	chunks [][]Record
	n      int
}

const chunkSize = 4096

func (s *recordStore) add(r Record) {
	if s.n%chunkSize == 0 {
		s.chunks = append(s.chunks, make([]Record, 0, chunkSize))
	}
	last := len(s.chunks) - 1
	s.chunks[last] = append(s.chunks[last], r)
	s.n++
}

func (s *recordStore) len() int { return s.n }

func (s *recordStore) each(f func(*Record)) {
	for _, c := range s.chunks {
		for i := range c {
			f(&c[i])
		}
	}
}

// cause identifies the node event a record belongs to (see Record.Event).
type cause struct {
	node  NodeID
	event int64
}

func (l *Logger) simStart(t int64, nodeCount int) {
	l.emit(Record{Time: t, Kind: KindSimStart, Level: LevelInfo, Count: int64(nodeCount), Node: NoNode, From: NoNode, To: NoNode})
}

// simEnd records the end of the run; stopped says why it ended early ("" if
// it ran out of events or reached its limits).
func (l *Logger) simEnd(t int64, steps int, stopped string) {
	l.emit(Record{Time: t, Kind: KindSimEnd, Level: LevelInfo, Count: int64(steps), Text: stopped, Node: NoNode, From: NoNode, To: NoNode})
}

func (l *Logger) output(c cause, t int64, e Emission) {
	l.emit(Record{Time: t, Kind: KindOutput, Level: LevelInfo, Node: c.node, Event: c.event,
		Name: e.Name, Text: e.Instance, Payload: e.Value, From: NoNode, To: NoNode})
}

func (l *Logger) note(c cause, t int64, text string) {
	l.emit(Record{Time: t, Kind: KindNote, Level: LevelInfo, Node: c.node, Event: c.event, Text: text, From: NoNode, To: NoNode})
}

func (l *Logger) violation(c cause, t int64, text string) {
	l.emit(Record{Time: t, Kind: KindViolation, Level: LevelWarn, Node: c.node, Event: c.event, Text: text, From: NoNode, To: NoNode})
}

func (l *Logger) stopRequest(c cause, t int64) {
	l.emit(Record{Time: t, Kind: KindStopRequest, Level: LevelInfo, Node: c.node, Event: c.event, From: NoNode, To: NoNode})
}

// run records the run's header; Payload holds the nodes, with their names,
// and Link and Count the seed and the replication, which a replay reuses for
// the algorithms' own random choices.
func (l *Logger) run(header string, nodes Nodes, seed int64, replication int) {
	l.emit(Record{Kind: KindRun, Level: LevelInfo, Text: header, Link: seed, Count: int64(replication), Payload: nodes, Node: NoNode, From: NoNode, To: NoNode})
}

func (l *Logger) schedule(ev *event) {
	l.emit(Record{Kind: KindSchedule, Level: LevelDebug, Name: ev.Type.String(), At: ev.Time,
		Node: ev.NodeID, From: ev.linkFrom(), To: ev.linkTo()})
}

// divergence records how a replayed run diverges; c is empty when it is
// found at the end of the run.
func (l *Logger) divergence(c cause, t int64, why string) {
	l.emit(Record{Time: t, Kind: KindDivergence, Level: LevelWarn, Node: c.node, Event: c.event, Text: why, From: NoNode, To: NoNode})
}

func (l *Logger) mark(t int64, label string) {
	l.emit(Record{Time: t, Kind: KindMark, Level: LevelInfo, Name: label, Node: NoNode, From: NoNode, To: NoNode})
}

func (l *Logger) nodeStart(c cause, t int64) {
	l.emit(Record{Time: t, Kind: KindNodeStart, Level: LevelInfo, Node: c.node, Event: c.event, From: NoNode, To: NoNode})
}

func (l *Logger) nodeCrash(t int64, id NodeID) {
	l.emit(Record{Time: t, Kind: KindNodeCrash, Level: LevelWarn, Node: id, From: NoNode, To: NoNode})
}

func (l *Logger) nodeRecover(t int64, id NodeID) {
	l.emit(Record{Time: t, Kind: KindNodeRecover, Level: LevelInfo, Node: id, From: NoNode, To: NoNode})
}

func (l *Logger) nodeByzantine(t int64, id NodeID) {
	l.emit(Record{Time: t, Kind: KindNodeByzantine, Level: LevelWarn, Node: id, From: NoNode, To: NoNode})
}

func (l *Logger) msgSend(c cause, t int64, id MsgID, to NodeID, payload any) {
	l.emit(Record{Time: t, Kind: KindMsgSend, Level: LevelDebug, Node: c.node, Event: c.event,
		From: id.From, To: to, Seq: id.Seq, Payload: payload})
}

func (l *Logger) msgScheduled(c cause, t int64, id MsgID, to NodeID, link, deliverAt int64, payload any) {
	l.emit(Record{Time: t, Kind: KindMsgSched, Level: LevelDebug, Node: c.node, Event: c.event,
		From: id.From, To: to, Seq: id.Seq, Link: link, At: deliverAt, Payload: payload})
}

// msgDeliver records a delivery; Text says if the message is not authentic
// (forged, tampered, replayed, duplicated).
func (l *Logger) msgDeliver(c cause, t int64, msg *Message) {
	l.emit(Record{Time: t, Kind: KindMsgDeliver, Level: LevelInfo, Node: c.node, Event: c.event,
		From: msg.From, To: msg.To, Seq: msg.id.Seq, Payload: msg.Payload, Text: msg.how()})
}

// advEvent records an action of the adversary that concerns a node or a
// link.
func (l *Logger) advEvent(k Kind, t int64, node, from, to NodeID, text string) {
	l.emit(Record{Time: t, Kind: k, Level: LevelWarn, Node: node, From: from, To: to, Text: text})
}

// advMessage records a message the adversary sends itself.
func (l *Logger) advMessage(k Kind, t int64, msg *Message, deliverAt int64) {
	l.emit(Record{Time: t, Kind: k, Level: LevelWarn, From: msg.From, To: msg.To, Seq: msg.id.Seq,
		At: deliverAt, Payload: msg.Payload, Text: msg.how(), Node: NoNode})
}

// advFate records the adversary's decision on a message in flight.
func (l *Logger) advFate(c cause, t int64, msg *Message, what string) {
	l.emit(Record{Time: t, Kind: KindAdvFate, Level: LevelWarn, Node: c.node, Event: c.event,
		From: msg.From, To: msg.To, Seq: msg.id.Seq, Text: what})
}

// msgDropped records a message that is not delivered: dropped at the send
// (not a neighbour, failed link; c is the sender's event) or at its
// destination (crashed node; c is the receiver's event).
func (l *Logger) msgDropped(c cause, t int64, id MsgID, to NodeID, reason string) {
	l.emit(Record{Time: t, Kind: KindMsgDrop, Level: LevelWarn, Node: c.node, Event: c.event,
		From: id.From, To: to, Seq: id.Seq, Text: reason})
}

// payloadMutated records a violation of payload immutability, detected when
// SimConfig.CheckPayloadIsolation is enabled.
func (l *Logger) payloadMutated(c cause, t int64, msg *Message, reason string) {
	l.emit(Record{Time: t, Kind: KindPayloadMutated, Level: LevelWarn, Node: c.node, Event: c.event,
		From: msg.From, To: msg.To, Seq: msg.id.Seq, Text: reason})
}

func (l *Logger) byzantineSend(c cause, t int64, to NodeID, payload any) {
	l.emit(Record{Time: t, Kind: KindByzSend, Level: LevelWarn, Node: c.node, Event: c.event,
		From: c.node, To: to, Payload: payload})
}

// timerSet records a timer being armed; timer is the name of a declared
// timer, "" for an anonymous one.
func (l *Logger) timerSet(c cause, t int64, timer string, fireAt int64) {
	l.emit(Record{Time: t, Kind: KindTimerSet, Level: LevelDebug, Node: c.node, Event: c.event, Name: timer, At: fireAt, From: NoNode, To: NoNode})
}

func (l *Logger) timerFire(c cause, t int64, timer string) {
	l.emit(Record{Time: t, Kind: KindTimerFire, Level: LevelInfo, Node: c.node, Event: c.event, Name: timer, From: NoNode, To: NoNode})
}

// timerDiscarded records a timer that did not fire: the node is crashed,
// the timer was set before the node's last crash and restart, or (declared
// timers) it was stopped or started again.
func (l *Logger) timerDiscarded(c cause, t int64, timer, reason string) {
	l.emit(Record{Time: t, Kind: KindTimerDiscard, Level: LevelDebug, Node: c.node, Event: c.event, Name: timer, Text: reason, From: NoNode, To: NoNode})
}

func (l *Logger) linkFail(t int64, from, to NodeID) {
	l.emit(Record{Time: t, Kind: KindLinkFail, Level: LevelWarn, From: from, To: to, Node: NoNode})
}

func (l *Logger) linkRecover(t int64, from, to NodeID) {
	l.emit(Record{Time: t, Kind: KindLinkRecover, Level: LevelInfo, From: from, To: to, Node: NoNode})
}
