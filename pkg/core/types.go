package core

import "fmt"

// NodeID identifies a node.
type NodeID string

// Message is a message delivered to a node (Algorithm.OnMessage).
type Message struct {
	// From is the sender as the receiver sees it: with the default threat
	// model, the true sender (authenticated channels).
	From NodeID
	// To is the receiver.
	To NodeID
	// Payload is the content, as sent. It must not be modified.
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

// String formats the message for logs and test failures.
func (m Message) String() string {
	return fmt.Sprintf("Message{from=%s, to=%s, payload=%v}", m.From, m.To, m.Payload)
}

// ActionType is the kind of an Action.
type ActionType string

// The kinds of actions an adversary sees and performs (Puppet.Honest,
// Puppet.Perform). The others (outputs, notes, stop requests) are internal.
const (
	// ActionSend sends Payload to SendTo.
	ActionSend ActionType = "SEND"
	// ActionSetTimer arms a timer that fires after Delay.
	ActionSetTimer ActionType = "SET_TIMER"

	actionOutput ActionType = "OUTPUT"
	actionNote   ActionType = "NOTE"
	actionStop   ActionType = "STOP"
)

// Action is one effect of a handler: a send, a timer, an output. Handlers
// record actions on their Node, and the simulator carries them out when the
// handler returns (the commit phase). Algorithms never build actions; an
// adversary does, to see what a corrupted node would do (Puppet.Honest) and
// to decide what it does instead (Puppet.Perform).
type Action struct {
	// Type is the kind of action.
	Type ActionType

	// SendTo is the receiver of an ActionSend.
	SendTo NodeID
	// Payload is the content of an ActionSend (and of internal actions).
	Payload any

	// Delay is the delay of an ActionSetTimer.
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
