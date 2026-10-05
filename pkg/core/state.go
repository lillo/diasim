package core

import "fmt"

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
// Two variables with the same name are the same variable.
type Var[T any] struct {
	name   string
	init   func() T
	stable bool
}

// NewVar declares a state variable whose value is the zero value of T until
// it is first set.
func NewVar[T any](name string) Var[T] {
	if name == "" {
		panic("core.NewVar: empty name")
	}
	return Var[T]{name: name}
}

// NewVarWith declares a state variable whose initial value is init(); use it
// for maps and slices, which can then be updated in place without a nil
// check:
//
//	var votes = core.NewVarWith("votes", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
//
//	votes.Get(n)[from] = true
func NewVarWith[T any](name string, init func() T) Var[T] {
	k := NewVar[T](name)
	k.init = init
	return k
}

// NewStableVar declares a variable on stable storage: it survives a crash
// and the clean restart that follows, like data a process writes to disk in
// the crash-recovery model (Raft's currentTerm, votedFor and log). A write is
// durable as soon as Set returns, i.e. before the messages of the handler
// are sent. Everything else a node holds is lost at a crash.
func NewStableVar[T any](name string) Var[T] {
	k := NewVar[T](name)
	k.stable = true
	return k
}

// NewStableVarWith is NewStableVar with an initial value (see NewVarWith).
func NewStableVarWith[T any](name string, init func() T) Var[T] {
	k := NewVarWith(name, init)
	k.stable = true
	return k
}

// Name returns the name of the variable.
func (k Var[T]) Name() string { return k.name }

// Stable reports whether the variable is on stable storage.
func (k Var[T]) Stable() bool { return k.stable }

// StateReader is something whose state variables can be read: a *Node in a
// handler, a NodeView in an oracle.
type StateReader interface {
	lookup(key string) (any, bool)
	lookupStable(key string) (any, bool)
}

// Get returns the value of the variable. If it was never set, Get returns
// the initial value (NewVarWith) or the zero value of T (NewVar); on a node,
// the initial value is stored, so that updates in place are kept.
func (k Var[T]) Get(r StateReader) T {
	look := r.lookup
	if k.stable {
		look = r.lookupStable
	}
	if v, ok := look(k.name); ok {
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
		if n.stable == nil {
			n.stable = make(map[string]any)
		}
		n.stable[k.name] = v
		return
	}
	n.state[k.name] = v
}

// Has reports whether the variable has a value (it was set, or read with an
// initial value).
func (k Var[T]) Has(r StateReader) bool {
	if k.stable {
		_, ok := r.lookupStable(k.name)
		return ok
	}
	_, ok := r.lookup(k.name)
	return ok
}
