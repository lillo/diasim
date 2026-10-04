package core

import "fmt"

type NodeID string

type Message struct {
	From    NodeID
	To      NodeID
	Payload any

	// id identifies the message in the trace.
	id MsgID
	// origin is who really sent it ("" for the adversary itself), and how
	// says whether the adversary forged, tampered with, replayed or
	// duplicated it ("" for an authentic message). Algorithms never see
	// them; the trace records them for the oracles.
	origin NodeID
	how    string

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

type ActionType string

const (
	ActionSend     ActionType = "SEND"
	ActionSetTimer ActionType = "SET_TIMER"

	actionOutput ActionType = "OUTPUT"
	actionNote   ActionType = "NOTE"
	actionStop   ActionType = "STOP"
)

type Action struct {
	Type ActionType

	SendTo  NodeID
	Payload any

	Delay int64

	// timer and timerGen identify a declared timer (see Timer); empty for
	// an anonymous timer set with Node.SetTimer.
	timer    string
	timerGen uint64

	// outName, outSem and instance describe an output value (actionOutput;
	// the value is in Payload). The text of a note is in Payload.
	outName  string
	outSem   Semantics
	instance string
}
