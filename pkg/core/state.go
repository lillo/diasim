package core

import (
	"runtime"
	"strings"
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
// Each declaration is a variable of its own: two packages can both declare
// a "received" without sharing it. Declare variables once, at package
// level: a variable declared in a handler would be a new one at every call.
// The name is what the dumps of a node's state print (qualified by the
// package).
type Var[T any] struct {
	name   string
	slot   int32 // the variable's number (see newSlot): its key in a node's state
	init   func() T
	stable bool
}

// slots numbers the variables as they are declared: each declaration is a
// variable of its own, whatever its name, and a node keeps its state by
// number. The numbers only key the storage: they do not depend on, nor
// affect, what a run does. names holds, by number, the name of each
// variable qualified by the package that declared it, for the dumps of the
// golden tests.
var slots struct {
	sync.Mutex
	names []string
}

func newSlot(name string) int32 {
	slots.Lock()
	defer slots.Unlock()
	slots.names = append(slots.names, declaringPackage(4)+"."+name)
	return int32(len(slots.names) - 1)
}

// slotName returns the qualified name of variable number s.
func slotName(s int32) string {
	slots.Lock()
	defer slots.Unlock()
	return slots.names[s]
}

// declaringPackage returns the name of the package of the function skip
// frames up the stack ("?" if unknown).
func declaringPackage(skip int) string {
	pc, _, _, ok := runtime.Caller(skip)
	if !ok {
		return "?"
	}
	fn := runtime.FuncForPC(pc).Name() // path/to/pkg.func or path/to/pkg.(*T).m
	if i := strings.LastIndex(fn, "/"); i >= 0 {
		fn = fn[i+1:]
	}
	if i := strings.Index(fn, "."); i >= 0 {
		fn = fn[:i]
	}
	return fn
}

func newVar[T any](name string, stable bool, init func() T) Var[T] {
	if name == "" {
		panic("core.NewVar: empty name")
	}
	return Var[T]{name: name, slot: newSlot(name), init: init, stable: stable}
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
		return v.(T) // only Set stores here, with a T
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
