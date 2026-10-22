package core

import "fmt"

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
	// origin is who really sent it (NoNode for the adversary itself).
	// Algorithms never see it; the trace records it for the oracles.
	origin NodeID
	// meta holds what few messages have: nil for an authentic message sent
	// without CheckPayloadIsolation.
	meta *msgMeta
}

// msgMeta is what only some messages carry. A message copied with its
// meta shares it, so the setters copy it before changing it.
type msgMeta struct {
	// how says whether the adversary forged, tampered with, replayed or
	// duplicated the message ("" for an authentic one).
	how string
	// fingerprint is the payload as it was when the send was committed;
	// set only when SimConfig.CheckPayloadIsolation is enabled.
	fingerprint string
}

func (m *Message) how() string {
	if m.meta == nil {
		return ""
	}
	return m.meta.how
}

func (m *Message) fingerprint() string {
	if m.meta == nil {
		return ""
	}
	return m.meta.fingerprint
}

func (m *Message) setHow(how string) {
	meta := msgMeta{fingerprint: m.fingerprint(), how: how}
	m.meta = &meta
}

func (m *Message) setFingerprint(fp string) {
	meta := msgMeta{how: m.how(), fingerprint: fp}
	m.meta = &meta
}

// payloadFingerprint renders a payload deeply enough to detect in-place
// changes to slices, maps and nested structs (map keys are printed sorted).
// Changes behind pointers are not detected: %#v prints pointer addresses.
func payloadFingerprint(p any) string { return fmt.Sprintf("%#v", p) }

// String formats the message for logs and test failures, with the node IDs.
func (m Message) String() string {
	return fmt.Sprintf("Message{from=%d, to=%d, payload=%v}", m.From, m.To, m.Payload)
}

// ActionType is the kind of an Action.
type ActionType string

// The kinds of actions a handler records, which an adversary sees and
// performs (Puppet.Honest, Puppet.Perform).
const (
	// ActionSend sends a message: Payload to To.
	ActionSend ActionType = "SEND"
	// ActionSetTimer arms a timer that fires after Delay.
	ActionSetTimer ActionType = "SET_TIMER"
	// ActionOutput emits the value of an output (Payload).
	ActionOutput ActionType = "OUTPUT"
	// ActionNote writes a note in the trace (Payload, its text).
	ActionNote ActionType = "NOTE"
	// ActionStop requests the end of the run (Node.RequestStop).
	ActionStop ActionType = "STOP"
)

// Action is one effect of a handler: a send, a timer, an output. Handlers
// record actions on their Node, and the simulator carries them out when the
// handler returns (the commit phase): an action is a command, which the
// adversary can inspect and change before it is carried out. Algorithms
// never build actions; an adversary reads them (Puppet.Honest), changes them
// (WithTo, WithPayload) and performs them (Puppet.Perform). Its fields are
// unexported, so that the commit phase can change how it represents them.
type Action struct {
	typ     ActionType
	to      NodeID // the receiver of an ActionSend
	payload any    // the content of an ActionSend (and of internal actions)
	delay   int64  // the delay of an ActionSetTimer

	// timer and timerGen identify a declared timer (see Timer); empty for
	// an anonymous timer set with Node.SetTimer.
	timer    *timerDecl
	timerGen uint64

	// outName, outSem and instance describe an output value (ActionOutput;
	// the value is in payload). The text of a note is in payload.
	outName  string
	outSem   Semantics
	instance string
}

// Type returns the kind of the action.
func (a Action) Type() ActionType { return a.typ }

// To returns the receiver of a send (NoNode for other actions).
func (a Action) To() NodeID { return a.to }

// Payload returns the content of a send.
func (a Action) Payload() any { return a.payload }

// Delay returns the delay of a timer.
func (a Action) Delay() int64 { return a.delay }
