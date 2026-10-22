package core

// Timer is a named timer of a node, declared once:
//
//	var election = core.NewTimer("election")
//
//	election.Start(n, timeout)   // (re)arm: fires once after timeout
//	election.Stop(n)             // it will not fire
//
//	func (a *Algorithm) OnTick(n *core.Node) {
//		switch {
//		case election.Fired(n): ...
//		case heartbeat.Fired(n): ...
//		}
//	}
//
// Each node has its own instance of every timer. Starting a timer that is
// pending resets it: the earlier deadline is discarded. A crash cancels
// every timer, and a node restarts with none. Each declaration is a timer
// of its own, whatever its name, which only labels it in the trace: declare
// timers once, at package level.
type Timer struct{ decl *timerDecl }

// timerDecl is the identity of a declared timer.
type timerDecl struct{ name string }

// NewTimer declares a timer.
func NewTimer(name string) Timer {
	if name == "" {
		panic("core.NewTimer: empty name")
	}
	return Timer{decl: &timerDecl{name: name}}
}

// Name returns the name of the timer.
func (t Timer) Name() string { return t.decl.name }

// String returns the name of the timer of an event or an action ("" for an
// anonymous timer).
func (d *timerDecl) String() string {
	if d == nil {
		return ""
	}
	return d.name
}

// timerState is the state of one declared timer on one node. Every Start,
// Every and Stop increments gen; a timer event fires only if it carries the
// current generation, so a reset or stopped timer never fires.
type timerState struct {
	gen     uint64
	pending bool
	period  int64 // > 0 for a periodic timer
}

func (t Timer) state(n *Node) *timerState {
	if n.timers == nil {
		n.timers = make(map[*timerDecl]*timerState)
	}
	st, ok := n.timers[t.decl]
	if !ok {
		st = &timerState{}
		n.timers[t.decl] = st
	}
	return st
}

// Start arms the timer to fire once after delay (at least 1). If it is
// pending, it is reset.
func (t Timer) Start(n *Node, delay int64) { t.arm(n, delay, 0) }

// Every arms the timer to fire every period (at least 1), the first time
// after one period, until it is stopped or started again.
func (t Timer) Every(n *Node, period int64) {
	if period < 1 {
		period = 1
	}
	t.arm(n, period, period)
}

func (t Timer) arm(n *Node, delay, period int64) {
	if delay < 1 {
		delay = 1
	}
	st := t.state(n)
	st.gen++
	st.pending = true
	st.period = period
	n.runtime.AddAction(Action{typ: ActionSetTimer, delay: delay, timer: t.decl, timerGen: st.gen})
}

// Stop cancels the timer; it does nothing if the timer is not pending.
func (t Timer) Stop(n *Node) {
	st := t.state(n)
	if st.pending {
		st.gen++
		st.pending = false
	}
}

// Pending reports whether the timer is armed and has not fired yet (a
// periodic timer stays pending until it is stopped).
func (t Timer) Pending(n *Node) bool {
	st, ok := n.timers[t.decl]
	return ok && st.pending
}

// Fired reports whether the OnTick being run is this timer's.
func (t Timer) Fired(n *Node) bool { return n.fired == t.decl }

// timerDue decides, when the event of a declared timer comes due, whether it
// fires. If not, reason says why: it was stopped, or reset (started again)
// since.
func timerDue(n *Node, ev *event) (fire bool, reason string) {
	st, ok := n.timers[ev.timer()]
	if !ok || st.gen != ev.timerGen() {
		if ok && st.pending {
			return false, "reset"
		}
		return false, "stopped"
	}
	if st.period == 0 {
		st.pending = false
	}
	return true, ""
}

// rearm returns the action that schedules the next round of a periodic
// timer that has just fired, or nil if the handler stopped or restarted it
// (or it is a one-shot timer).
func rearm(n *Node, ev *event) *Action {
	st, ok := n.timers[ev.timer()]
	if !ok || st.gen != ev.timerGen() || st.period == 0 {
		return nil
	}
	return &Action{typ: ActionSetTimer, delay: st.period, timer: ev.timer(), timerGen: st.gen}
}
