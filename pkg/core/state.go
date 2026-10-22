package core

import (
	"fmt"
	"sync"
)

// Var is a typed state variable of the nodes, declared once and used by
// every handler of the algorithm (and by the oracles, through
// Simulator.Inspect):
//
//	var term = core.NewVar[int64]("term")
//
//	term.Set(n, term.Get(n)+1)
//
// The declaration is shared, the value is not: every node has its own value
// of the variable, and Get and Set take the node whose value they read or
// write. Think of a table with a row per node and a column per variable;
// a Var names a column. (Per-node state must never be kept in fields of the
// Algorithm value: there is one for the whole run, shared by all nodes.)
//
// A misspelt variable is a compile error, and no type assertion is needed.
// Two variables with the same name and the same storage (both volatile, or
// both stable) are the same variable.
type Var[T any] struct {
	name   string
	slot   int32 // the variable's number (see slotOf): its key in a node's state
	init   func() T
	stable bool
}

// slots numbers the variables by name, so that a node keeps its state by
// number instead of by name: the same name (and storage) is the same
// number, wherever and whenever it is declared. The numbers only key the
// storage: they do not depend on, nor affect, what a run does.
var slots struct {
	sync.Mutex
	byKey map[slotKey]int32
	names []string // by number
}

type slotKey struct {
	name   string
	stable bool
}

func slotOf(name string, stable bool) int32 {
	slots.Lock()
	defer slots.Unlock()
	k := slotKey{name, stable}
	if s, ok := slots.byKey[k]; ok {
		return s
	}
	if slots.byKey == nil {
		slots.byKey = map[slotKey]int32{}
	}
	s := int32(len(slots.names))
	slots.byKey[k] = s
	slots.names = append(slots.names, name)
	return s
}

// slotName returns the name of variable number s.
func slotName(s int32) string {
	slots.Lock()
	defer slots.Unlock()
	return slots.names[s]
}

func newVar[T any](name string, stable bool, init func() T) Var[T] {
	if name == "" {
		panic("core.NewVar: empty name")
	}
	return Var[T]{name: name, slot: slotOf(name, stable), init: init, stable: stable}
}

// NewVar declares a state variable whose value is the zero value of T until
// it is first set.
func NewVar[T any](name string) Var[T] { return newVar[T](name, false, nil) }

// NewVarWith declares a state variable whose initial value is init(); use it
// for maps and slices, which can then be updated in place without a nil
// check:
//
//	var votes = core.NewVarWith("votes", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
//
//	votes.Get(n)[from] = true
func NewVarWith[T any](name string, init func() T) Var[T] { return newVar(name, false, init) }

// NewStableVar declares a variable on stable storage: it survives a crash
// and the clean restart that follows, like data a process writes to disk in
// the crash-recovery model (Raft's currentTerm, votedFor and log). A write is
// durable as soon as Set returns, i.e. before the messages of the handler
// are sent. Everything else a node holds is lost at a crash.
func NewStableVar[T any](name string) Var[T] { return newVar[T](name, true, nil) }

// NewStableVarWith is NewStableVar with an initial value (see NewVarWith).
func NewStableVarWith[T any](name string, init func() T) Var[T] {
	return newVar(name, true, init)
}

// Name returns the name of the variable.
func (k Var[T]) Name() string { return k.name }

// Stable reports whether the variable is on stable storage.
func (k Var[T]) Stable() bool { return k.stable }

// StateReader is something whose state variables can be read: a *Node in a
// handler, a NodeView in an oracle.
type StateReader interface {
	lookup(slot int32) (any, bool)
	lookupStable(slot int32) (any, bool)
}

// state is the state of a node, volatile or stable: the variables it has a
// value of, by number. It is a short list (an algorithm has a handful of
// variables), searched from the start; a node has only the variables it
// used.
type state []entry

type entry struct {
	slot int32
	v    any
}

func (st state) get(slot int32) (any, bool) {
	for i := range st {
		if st[i].slot == slot {
			return st[i].v, true
		}
	}
	return nil, false
}

func (st *state) set(slot int32, v any) {
	for i := range *st {
		if (*st)[i].slot == slot {
			(*st)[i].v = v
			return
		}
	}
	*st = append(*st, entry{slot, v})
}

// Get returns the value of the variable. If it was never set, Get returns
// the initial value (NewVarWith) or the zero value of T (NewVar); on a node,
// the initial value is stored, so that updates in place are kept.
func (k Var[T]) Get(r StateReader) T {
	look := r.lookup
	if k.stable {
		look = r.lookupStable
	}
	if v, ok := look(k.slot); ok {
		if v == nil { // a nil stored in a variable of interface type
			var zero T
			return zero
		}
		t, ok := v.(T)
		if !ok {
			var zero T
			panic(fmt.Sprintf("state variable %q holds a %T, not a %T", k.name, v, zero))
		}
		return t
	}
	var v T
	if k.init != nil {
		v = k.init()
		if n, ok := r.(*Node); ok {
			k.store(n, v)
		}
	}
	return v
}

// Set sets the value of the variable.
func (k Var[T]) Set(n *Node, v T) { k.store(n, v) }

func (k Var[T]) store(n *Node, v T) {
	if k.stable {
		n.stable.set(k.slot, v)
		return
	}
	n.state.set(k.slot, v)
}

// Has reports whether the variable has a value (it was set, or read with an
// initial value).
func (k Var[T]) Has(r StateReader) bool {
	if k.stable {
		_, ok := r.lookupStable(k.slot)
		return ok
	}
	_, ok := r.lookup(k.slot)
	return ok
}
