package core

import (
	"fmt"
	"iter"
	"math"
	"sort"
)

// advRuntime runs the adversary: it calls
// Start, OnSend and OnInstant, and carries out the actions of Control,
// within the threat model and the budget.
type advRuntime struct {
	s      *Simulator
	adv    Adversary
	threat ThreatModel
	budget Budget
	rng    *Rand

	corruptions, crashes int
	pending              map[NodeID]bool // corruptions decided, not yet effective
	links                map[[2]NodeID]bool
	slow                 map[NodeID]slowdown
	knowledge            []any
	known                map[string]bool
	seen                 map[MsgID]*Message // for Redeliver
	injected             int64              // sequence of the adversary's own messages

	// inInstant is set while an instant is processed: a change of node
	// status decided then (from OnSend or OnEvent) waits in deferred until
	// the instant closes, so that no node changes status in the middle of
	// an instant. Decided from Start or OnInstant, it takes effect at once.
	inInstant bool
	deferred  []func()
	crashing  map[NodeID]bool // crashes decided, not yet effective
	releasing map[NodeID]bool // releases decided, not yet effective
}

type slowdown struct {
	factor float64
	until  int64
}

// delivery is one delivery of a message in flight, after the adversary.
type delivery struct {
	to      NodeID
	payload any
	delay   int64
	how     string // "", "tampered", "duplicated"
}

func newAdvRuntime(s *Simulator, adv Adversary) *advRuntime {
	rt := &advRuntime{s: s, adv: adv, threat: s.cfg.Threat, rng: s.rs.rand(streamAdvGlobal, ""),
		pending: map[NodeID]bool{}, links: map[[2]NodeID]bool{}, slow: map[NodeID]slowdown{},
		crashing: map[NodeID]bool{}, releasing: map[NodeID]bool{},
		known: map[string]bool{}, seen: map[MsgID]*Message{}}
	if s.cfg.Byzantine != nil {
		rt.budget = s.cfg.Byzantine.Budget
	}
	return rt
}

// ── View ─────────────────────────────────────────────────────────────────────

func (rt *advRuntime) Now() int64     { return rt.s.time }
func (rt *advRuntime) Rand() *Rand    { return rt.rng }
func (rt *advRuntime) Budget() Budget { return rt.budget }

func (rt *advRuntime) Nodes() []NodeID { return rt.s.cfg.Nodes.All() }
func (rt *advRuntime) Names() Nodes    { return rt.s.cfg.Nodes }

// name and msg print a node and a message by name, for the trace.
func (rt *advRuntime) name(id NodeID) string { return rt.s.cfg.Nodes.Name(id) }
func (rt *advRuntime) msg(id MsgID) string   { return rt.s.cfg.Nodes.Msg(id) }

func (rt *advRuntime) Neighbors(id NodeID) iter.Seq[NodeID] { return neighbors(rt.s.cfg.Topology, id) }

func (rt *advRuntime) IsByzantine(id NodeID) bool { return rt.s.IsByzantine(id) }

func (rt *advRuntime) IsCrashed(id NodeID) bool { return rt.s.IsCrashed(id) }

func (rt *advRuntime) Correct() []NodeID {
	var out []NodeID
	for _, id := range rt.s.cfg.Nodes.All() {
		if rt.s.IsUp(id) {
			out = append(out, id)
		}
	}
	return out
}

func (rt *advRuntime) Puppets() []NodeID {
	var out []NodeID
	for _, id := range rt.s.cfg.Nodes.All() {
		if rt.s.IsByzantine(id) {
			out = append(out, id)
		}
	}
	return out
}

// visible reports whether the adversary may look inside node id.
func (rt *advRuntime) visible(id NodeID) bool {
	return rt.threat.Knowledge == Full || rt.s.IsByzantine(id)
}

func (rt *advRuntime) Inspect(id NodeID) NodeView {
	if !rt.visible(id) {
		return NodeView{}
	}
	return rt.s.Inspect(id)
}

func (rt *advRuntime) Emissions(id NodeID) []Emission {
	if !rt.visible(id) {
		return nil
	}
	return rt.s.Emissions(id)
}

func (rt *advRuntime) Knowledge() []any {
	if rt.threat.Knowledge != Observed {
		return nil
	}
	return append([]any(nil), rt.knowledge...)
}

// learn adds a payload to what the adversary knows (Observed knowledge).
func (rt *advRuntime) learn(p any) {
	if rt.threat.Knowledge != Observed || p == nil {
		return
	}
	k := fmt.Sprintf("%T %#v", p, p)
	if rt.known[k] {
		return
	}
	rt.known[k] = true
	rt.knowledge = append(rt.knowledge, p)
	rt.s.log.advEvent(KindAdvLearn, rt.s.time, NoNode, NoNode, NoNode, rt.s.cfg.Nodes.Sprint(p))
}

// ── Control ──────────────────────────────────────────────────────────────────

func (rt *advRuntime) refuse(format string, args ...any) error {
	why := fmt.Sprintf(format, args...)
	rt.s.log.advEvent(KindAdvRefused, rt.s.time, NoNode, NoNode, NoNode, why)
	return fmt.Errorf("adversary: %s", why)
}

func (rt *advRuntime) node(id NodeID) *Node { return rt.s.node(id) }

func (rt *advRuntime) Corrupt(id NodeID) error {
	n := rt.node(id)
	switch {
	case n == nil:
		return rt.refuse("corrupt %s: no such node", rt.name(id))
	case n.byzantine || rt.pending[id]:
		return rt.refuse("corrupt %s: already corrupted", rt.name(id))
	case n.crashed:
		return rt.refuse("corrupt %s: node crashed", rt.name(id))
	case rt.corruptions >= rt.budget.Corruptions:
		return rt.refuse("corrupt %s: budget of %d corruptions exhausted", rt.name(id), rt.budget.Corruptions)
	case rt.budget.Simultaneous > 0 && len(rt.Puppets())+len(rt.pending) >= rt.budget.Simultaneous:
		return rt.refuse("corrupt %s: at most %d nodes corrupted at once", rt.name(id), rt.budget.Simultaneous)
	}
	rt.corruptions++
	rt.pending[id] = true
	if rt.budget.Delay > 0 {
		rt.s.pushEvent(&event{Time: later(rt.s.time, rt.budget.Delay), Type: evCorrupt, NodeID: id})
		return nil
	}
	rt.whenSafe(func() { rt.corruptNow(id) })
	return nil
}

// corruptNow makes the node a puppet (at once, or when a delayed corruption
// becomes effective).
func (rt *advRuntime) corruptNow(id NodeID) {
	delete(rt.pending, id)
	n := rt.node(id)
	if n == nil || n.crashed {
		return
	}
	n.corrupt()
	rt.s.log.nodeByzantine(rt.s.time, id)
}

func (rt *advRuntime) Release(id NodeID) error {
	n := rt.node(id)
	switch {
	case n == nil || !n.byzantine || rt.releasing[id]:
		return rt.refuse("release %s: not corrupted", rt.name(id))
	case n.crashed || rt.crashing[id]:
		return rt.refuse("release %s: node crashed", rt.name(id))
	}
	rt.releasing[id] = true
	rt.whenSafe(func() {
		delete(rt.releasing, id)
		if n.crashed {
			return
		}
		n.byzantine = false
		t := rt.s.time
		rt.s.log.advEvent(KindNodeRelease, t, id, NoNode, NoNode, "")
		// A clean restart, as a correct node.
		rt.asInstant(func() {
			h := rt.s.hd.restart(n, t)
			rt.s.commit.commitNodeEvent(t, n, &event{Time: t, Type: evStart, NodeID: id}, h)
		})
	})
	return nil
}

func (rt *advRuntime) Crash(id NodeID) error {
	n := rt.node(id)
	switch {
	case n == nil:
		return rt.refuse("crash %s: no such node", rt.name(id))
	case n.crashed || rt.crashing[id]:
		return rt.refuse("crash %s: already crashed", rt.name(id))
	case rt.crashes >= rt.budget.Crashes:
		return rt.refuse("crash %s: budget of %d crashes exhausted", rt.name(id), rt.budget.Crashes)
	}
	rt.crashes++
	rt.crashing[id] = true
	rt.whenSafe(func() {
		delete(rt.crashing, id)
		n.crash()
		rt.s.log.nodeCrash(rt.s.time, id)
	})
	return nil
}

func (rt *advRuntime) Slow(id NodeID, factor float64, until int64) error {
	if rt.node(id) == nil || factor < 1 {
		return rt.refuse("slow %s: no such node, or factor %.2f < 1", rt.name(id), factor)
	}
	rt.slow[id] = slowdown{factor: factor, until: until}
	rt.s.log.advEvent(KindNodeSlow, rt.s.time, id, NoNode, NoNode, fmt.Sprintf("x%.2f until t=%d", factor, until))
	return nil
}

// slowed applies a slowdown to the delay of a message sent by n at time t.
func (rt *advRuntime) slowed(n *Node, t, delay int64) int64 {
	if sd, ok := rt.slow[n.id]; ok && t < sd.until {
		return int64(math.Min(math.Ceil(float64(delay)*sd.factor), math.MaxInt64/2))
	}
	return delay
}

func (rt *advRuntime) Inject(from, to NodeID, payload any, delay int64) error {
	src, dst := rt.node(from), rt.node(to)
	switch {
	case src == nil || dst == nil:
		return rt.refuse("inject %s→%s: no such node", rt.name(from), rt.name(to))
	case !rt.s.cfg.Topology.HasEdge(from, to):
		return rt.refuse("inject %s→%s: not a link", rt.name(from), rt.name(to))
	case !src.byzantine && !rt.threat.Forge:
		return rt.refuse("inject %s→%s: %s is not corrupted and the threat model does not allow forging", rt.name(from), rt.name(to), rt.name(from))
	}
	if delay < 1 {
		delay = 1
	}
	msg := &Message{From: from, To: to, Payload: payload, origin: NoNode}
	if src.byzantine {
		src.sent++
		msg.id, msg.origin = MsgID{From: from, Seq: src.sent}, from
	} else {
		rt.injected++
		msg.id = MsgID{From: from, Seq: -rt.injected}
		msg.setHow("forged")
	}
	rt.deliverLater(msg, delay, KindAdvInject)
	return nil
}

func (rt *advRuntime) Redeliver(id MsgID, to NodeID, delay int64) error {
	orig, ok := rt.seen[id]
	switch {
	case !rt.threat.Replay:
		return rt.refuse("redeliver %s: the threat model does not allow replay", rt.msg(id))
	case !ok:
		return rt.refuse("redeliver %s: message not seen", rt.msg(id))
	case rt.node(to) == nil:
		return rt.refuse("redeliver %s: no node %s", rt.msg(id), rt.name(to))
	case to != orig.To && !rt.threat.Tamper && !rt.s.IsByzantine(orig.From):
		return rt.refuse("redeliver %s to %s: changing the receiver is tampering, which the threat model does not allow", rt.msg(id), rt.name(to))
	case !rt.s.cfg.Topology.HasEdge(orig.From, to):
		return rt.refuse("redeliver %s to %s: not a link", rt.msg(id), rt.name(to))
	}
	if delay < 1 {
		delay = 1
	}
	msg := &Message{From: orig.From, To: to, Payload: orig.Payload, id: orig.id, origin: orig.origin}
	msg.setHow("replayed")
	rt.deliverLater(msg, delay, KindAdvReplay)
	return nil
}

// deliverLater schedules a message the adversary sends itself.
func (rt *advRuntime) deliverLater(msg *Message, delay int64, kind Kind) {
	t := rt.s.time
	rt.injected++
	rt.s.queue.Push(&event{Time: later(t, delay), Type: evMessage, NodeID: msg.To, Msg: msg,
		CreatedAt: t, Origin: NoNode, SeqNum: rt.injected})
	rt.s.log.advMessage(kind, t, msg, later(t, delay))
}

// ── Hooks ────────────────────────────────────────────────────────────────────

func (rt *advRuntime) start() { rt.adv.Start(rt) }

// openInstant marks the start of an instant.
func (rt *advRuntime) openInstant() { rt.inInstant = true }

// closeInstant applies the changes of status decided during the instant,
// in the order they were decided — and those they cause in turn — then
// calls OnInstant.
func (rt *advRuntime) closeInstant() {
	rt.drain()
	rt.inInstant = false
	rt.adv.OnInstant(rt)
}

// drain applies the deferred changes of status, including the ones that
// applying them defers.
func (rt *advRuntime) drain() {
	for len(rt.deferred) > 0 {
		f := rt.deferred[0]
		rt.deferred = rt.deferred[1:]
		f()
	}
}

// asInstant runs f, which runs handlers and commits (the restart of a
// released node), as part of an instant: the changes of status it causes
// (the adversary reacting to the node's sends) wait until f is over.
func (rt *advRuntime) asInstant(f func()) {
	was := rt.inInstant
	rt.inInstant = true
	f()
	rt.inInstant = was
	if !was {
		rt.drain()
	}
}

// whenSafe runs f at once, or at the end of the instant if one is being
// processed.
func (rt *advRuntime) whenSafe(f func()) {
	if rt.inInstant {
		rt.deferred = append(rt.deferred, f)
		return
	}
	f()
}

// onSend gives a message in flight to the adversary and returns its
// deliveries (none if dropped).
func (rt *advRuntime) onSend(cs cause, t int64, n *Node, msg *Message, delay int64) []delivery {
	delay = rt.slowed(n, t, delay)
	if rt.threat.Replay {
		rt.seen[msg.id] = msg
	}
	own := n.byzantine // a puppet's messages are the adversary's
	m := InFlight{ID: msg.id, From: msg.From, To: msg.To, SentAt: t, Delay: delay}
	if own || !rt.threat.Opaque {
		m.Payload = msg.Payload
		if !own {
			rt.learn(msg.Payload)
		}
	}
	f := rt.adv.OnSend(rt, m)
	keep := []delivery{{to: msg.To, payload: msg.Payload, delay: delay}}
	if f == (Fate{}) || fateEmpty(f) {
		return keep
	}
	link := [2]NodeID{msg.From, msg.To}
	if !own && rt.budget.Links > 0 && !rt.links[link] {
		if len(rt.links) >= rt.budget.Links {
			rt.refuse("link %s→%s: budget of %d links exhausted", rt.name(msg.From), rt.name(msg.To), rt.budget.Links)
			return keep
		}
		rt.links[link] = true
	}
	switch {
	case f.Drop && !own && !rt.threat.Drop:
		rt.refuse("drop %s: the threat model does not allow dropping messages", rt.msg(msg.id))
		return keep
	case (f.Redirect || f.Replace != nil) && !own && !rt.threat.Tamper:
		rt.refuse("tamper with %s: the threat model does not allow it", rt.msg(msg.id))
		return keep
	case f.Copies > 0 && !own && !rt.threat.Replay:
		rt.refuse("duplicate %s: the threat model does not allow replay", rt.msg(msg.id))
		return keep
	}
	if f.Drop {
		rt.s.log.advFate(cs, t, msg, "dropped")
		return nil
	}
	d := keep[0]
	var what []string
	if f.Delay > 0 {
		d.delay = f.Delay
		what = append(what, fmt.Sprintf("delayed to %d", f.Delay))
	}
	if f.Redirect {
		if rt.node(f.To) == nil {
			rt.refuse("redirect %s: no node %s", rt.msg(msg.id), rt.name(f.To))
			return keep
		}
		d.to, d.how = f.To, "tampered"
		what = append(what, "redirected to "+rt.name(f.To))
	}
	if f.Replace != nil {
		d.payload, d.how = f.Replace, "tampered"
		what = append(what, "replaced by "+rt.s.cfg.Nodes.Sprint(f.Replace))
	}
	out := []delivery{d}
	for i := 0; i < f.Copies; i++ {
		c := d
		c.how = "duplicated"
		out = append(out, c)
	}
	if f.Copies > 0 {
		what = append(what, fmt.Sprintf("%d copies", f.Copies))
	}
	rt.s.log.advFate(cs, t, msg, joinWhat(what))
	return out
}

func fateEmpty(f Fate) bool {
	return !f.Drop && f.Delay <= 0 && f.Copies <= 0 && !f.Redirect && f.Replace == nil
}

func joinWhat(w []string) string {
	sort.Strings(w)
	out := ""
	for i, s := range w {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}
