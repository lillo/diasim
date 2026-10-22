// Package bracha implements Bracha's reliable broadcast (G. Bracha,
// "Asynchronous Byzantine Agreement Protocols", Information and Computation
// 75(2), 1987; see also Cachin, Guerraoui and Rodrigues, "Introduction to
// Reliable and Secure Distributed Programming", 2011).
//
// One process, the broadcaster, broadcasts a value to n processes, up to F
// of which may be Byzantine, with n > 3F:
//
//  1. SEND: the broadcaster sends (SEND, v) to all.
//  2. ECHO: on the first (SEND, v) from the broadcaster, a process sends
//     (ECHO, v) to all.
//  3. READY: on ECHO(v) from more than (n+F)/2 distinct processes, or on
//     READY(v) from F+1 distinct processes, a process that has not sent
//     READY yet sends (READY, v) to all.
//  4. DELIVER: on READY(v) from 2F+1 distinct processes, a process delivers
//     v (once).
//
// Guarantees, if at most F processes are Byzantine:
//   - validity: if the broadcaster is correct, every correct process
//     delivers its value;
//   - no duplication: a correct process delivers at most once;
//   - integrity (no creation): if the broadcaster is correct, a correct
//     process delivers only its value;
//   - consistency: no two correct processes deliver different values;
//   - totality: if a correct process delivers, every correct process does.
//
// Assumptions: a full mesh (every process sends to every other; the cluster
// is Algorithm.Cluster, or the process and its neighbours); authenticated
// channels (a message's sender is genuine); values that are comparable
// (messages with values that are not, e.g. slices, are ignored).
//
// Crash-recovery: what a process has sent and delivered is on stable
// storage, so a process that restarts never echoes or readies a second
// value and never delivers twice. The vote counts are not: a process that
// was down while the votes went by may never deliver, since Bracha's
// algorithm does not retransmit. Such a process counts as faulty with
// respect to totality.
//
// Output: outputs.Deliver with the delivered value.
package bracha

import (
	"fmt"
	"reflect"

	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/outputs"
)

// ── Messages ─────────────────────────────────────────────────────────────────

// Kind is the kind of a message.
type Kind string

// The kinds of messages.
const (
	Send  Kind = "SEND"
	Echo  Kind = "ECHO"
	Ready Kind = "READY"
)

// Msg is a message of the protocol.
type Msg struct {
	Kind  Kind
	Value any
}

func (m Msg) String() string { return fmt.Sprintf("BRACHA_%s(%v)", m.Kind, m.Value) }

// ── State ────────────────────────────────────────────────────────────────────

// votes are, per value, the processes that sent it.
type votes = map[any]map[core.NodeID]bool

func newVotes() votes { return votes{} }

var (
	// On stable storage: what the process has done.
	stateSendReceived = core.NewStableVar[bool]("sendReceived") // processed the broadcaster's SEND
	stateReadySent    = core.NewStableVar[bool]("readySent")    // sent READY
	stateDelivered    = core.NewStableVar[bool]("delivered")    // delivered
	stateValue        = core.NewStableVar[any]("value")         // the delivered value

	// Volatile: the votes received.
	stateEchos   = core.NewVarWith("echos", newVotes)
	stateReadies = core.NewVarWith("readies", newVotes)
)

// ── Algorithm ────────────────────────────────────────────────────────────────

// Algorithm is Bracha's reliable broadcast.
type Algorithm struct {
	// Cluster lists every process; empty means the process and its
	// neighbours (correct only on a full mesh).
	Cluster []core.NodeID
	// Broadcaster is the process that broadcasts Value.
	Broadcaster core.NodeID
	Value       any
	// F is the number of Byzantine processes tolerated; it must satisfy
	// n > 3F.
	F int
}

func (a *Algorithm) size(n *core.Node) int {
	if len(a.Cluster) > 0 {
		return len(a.Cluster)
	}
	return n.Degree() + 1
}

func (a *Algorithm) OnStart(n *core.Node) {
	if size := a.size(n); size <= 3*a.F {
		panic(fmt.Sprintf("bracha: n = %d processes cannot tolerate F = %d (n > 3F is required)", size, a.F))
	}
	if n.ID() == a.Broadcaster && !stateSendReceived.Get(n) {
		if !comparable(a.Value) {
			panic(fmt.Sprintf("bracha: the value %v (%T) is not comparable", a.Value, a.Value))
		}
		n.Broadcast(Msg{Kind: Send, Value: a.Value})
		a.echo(n, a.Value) // the broadcaster acts on its own SEND
	}
}

func (a *Algorithm) OnMessage(n *core.Node, msg core.Message) {
	m, ok := msg.Payload.(Msg)
	if !ok || !comparable(m.Value) {
		return
	}
	switch m.Kind {
	case Send:
		if msg.From == a.Broadcaster && !stateSendReceived.Get(n) {
			a.echo(n, m.Value)
		}
	case Echo:
		vote(stateEchos.Get(n), m.Value, msg.From)
		a.check(n, m.Value)
	case Ready:
		vote(stateReadies.Get(n), m.Value, msg.From)
		a.check(n, m.Value)
	}
}

func (a *Algorithm) OnTick(*core.Node) {}

// echo sends ECHO(v) to all, once, and counts the process's own echo.
func (a *Algorithm) echo(n *core.Node, v any) {
	stateSendReceived.Set(n, true)
	n.Broadcast(Msg{Kind: Echo, Value: v})
	vote(stateEchos.Get(n), v, n.ID())
	a.check(n, v)
}

// check applies the READY and DELIVER rules for value v.
func (a *Algorithm) check(n *core.Node, v any) {
	echos := len(stateEchos.Get(n)[v])
	readies := len(stateReadies.Get(n)[v])
	if !stateReadySent.Get(n) && (2*echos > a.size(n)+a.F || readies >= a.F+1) {
		stateReadySent.Set(n, true)
		n.Broadcast(Msg{Kind: Ready, Value: v})
		vote(stateReadies.Get(n), v, n.ID())
		readies = len(stateReadies.Get(n)[v])
	}
	if !stateDelivered.Get(n) && readies >= 2*a.F+1 {
		stateDelivered.Set(n, true)
		stateValue.Set(n, v)
		outputs.Deliver.Emit(n, v)
	}
}

func vote(vs votes, v any, from core.NodeID) {
	if vs[v] == nil {
		vs[v] = map[core.NodeID]bool{}
	}
	vs[v][from] = true
}

// comparable reports whether v can be used as a map key (and compared with
// ==): values are identified by equality, not by how they print. A struct or
// an array with a field of type any is comparable as a type, but not when
// the field holds a slice: for those it looks at the value (which costs an
// allocation), for the others the type is enough.
func comparable(v any) bool {
	if v == nil {
		return true
	}
	switch t := reflect.TypeOf(v); t.Kind() {
	case reflect.Struct, reflect.Array:
		return reflect.ValueOf(v).Comparable()
	default:
		return t.Comparable()
	}
}

// ── Oracles ──────────────────────────────────────────────────────────────────

// Delivered reports whether process id delivered.
func Delivered(sim *core.Simulator, id core.NodeID) bool {
	return stateDelivered.Get(sim.Inspect(id))
}

// DeliveredValue returns the value process id delivered, if any.
func DeliveredValue(sim *core.Simulator, id core.NodeID) (any, bool) {
	view := sim.Inspect(id)
	return stateValue.Get(view), stateDelivered.Get(view)
}

// CountCorrectDeliveries returns how many correct processes delivered the
// expected value (equal in type and content), out of the correct
// processes.
func CountCorrectDeliveries(sim *core.Simulator, ids []core.NodeID, expected any) (delivered, total int) {
	for _, id := range ids {
		if !sim.IsCorrect(id) {
			continue
		}
		total++
		if v, ok := DeliveredValue(sim, id); ok && reflect.DeepEqual(v, expected) {
			delivered++
		}
	}
	return
}

// AllCorrectDelivered reports whether every correct process delivered the
// expected value.
func AllCorrectDelivered(sim *core.Simulator, ids []core.NodeID, expected any) bool {
	d, t := CountCorrectDeliveries(sim, ids, expected)
	return t > 0 && d == t
}
