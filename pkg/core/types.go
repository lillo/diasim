package core

import "fmt"

type NodeID string

type EventType string

const (
	EventMessage     EventType = "MESSAGE"
	EventTick        EventType = "TICK"
	EventStart       EventType = "START"
	EventCrash       EventType = "CRASH"
	EventLinkFail    EventType = "LINK_FAIL"
	EventLinkRecover EventType = "LINK_RECOVER"
	EventNodeRecover EventType = "NODE_RECOVER"
)

type Message struct {
	From    NodeID
	To      NodeID
	Payload any

	// fingerprint is the payload as it was when the send was committed; set
	// only when SimConfig.CheckPayloadIsolation is enabled.
	fingerprint string
}

// payloadFingerprint renders a payload deeply enough to detect in-place
// changes to slices, maps and nested structs (map keys are printed sorted).
// Changes behind pointers are not detected: %#v prints pointer addresses.
func payloadFingerprint(p any) string { return fmt.Sprintf("%#v", p) }

func (m Message) String() string {
	return fmt.Sprintf("Message{from=%s, to=%s, payload=%v}", m.From, m.To, m.Payload)
}

type Event struct {
	Time   int64
	Type   EventType
	NodeID NodeID
	SeqNum int64

	// Origin is the node whose commit created the event ("" for events the
	// simulator schedules itself). In the sequential engine SeqNum alone is
	// unique; in the parallel engine each logical process numbers its own
	// events, and (SeqNum, Origin) makes the order total and deterministic.
	Origin NodeID

	// RestartCount, for timer events, is the restart count of the node when
	// the timer was set. If the node has restarted since, the timer was set
	// before a crash and is discarded instead of firing on the restarted node.
	RestartCount uint64

	Msg *Message

	LinkFrom NodeID
	LinkTo   NodeID
}

func (e *Event) Less(other *Event) bool {
	if e.Time != other.Time {
		return e.Time < other.Time
	}
	if e.SeqNum != other.SeqNum {
		return e.SeqNum < other.SeqNum
	}
	return e.Origin < other.Origin
}

func (e *Event) String() string {
	switch e.Type {
	case EventMessage:
		return fmt.Sprintf("Event{t=%d, %s, node=%s, msg=%s, seq=%d}", e.Time, e.Type, e.NodeID, e.Msg, e.SeqNum)
	case EventLinkFail, EventLinkRecover:
		return fmt.Sprintf("Event{t=%d, %s, link=%s->%s, seq=%d}", e.Time, e.Type, e.LinkFrom, e.LinkTo, e.SeqNum)
	default:
		return fmt.Sprintf("Event{t=%d, %s, node=%s, seq=%d}", e.Time, e.Type, e.NodeID, e.SeqNum)
	}
}

type ActionType string

const (
	ActionSend     ActionType = "SEND"
	ActionSetTimer ActionType = "SET_TIMER"
)

type Action struct {
	Type ActionType

	SendTo  NodeID
	Payload any

	Delay int64
}
