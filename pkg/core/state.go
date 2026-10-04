package core

import "fmt"

// Key is a typed state variable of a node, declared once and used by every
// handler of the algorithm (and by the oracles, through Simulator.Inspect):
//
//	var term = core.NewKey[int64]("term")
//
//	term.Set(n, term.Get(n)+1)
//
// A misspelt variable is a compile error, and no type assertion is needed.
// Two keys with the same name are the same variable.
type Key[T any] struct {
	name   string
	init   func() T
	stable bool
}

// NewKey declares a state variable whose value is the zero value of T until
// it is first set.
func NewKey[T any](name string) Key[T] {
	if name == "" {
		panic("core.NewKey: empty name")
	}
	return Key[T]{name: name}
}

// NewKeyWith declares a state variable whose initial value is init(); use it
// for maps and slices, which can then be updated in place without a nil
// check:
//
//	var votes = core.NewKeyWith("votes", func() map[core.NodeID]bool { return map[core.NodeID]bool{} })
//
//	votes.Get(n)[from] = true
func NewKeyWith[T any](name string, init func() T) Key[T] {
	k := NewKey[T](name)
	k.init = init
	return k
}

// NewStableKey declares a variable on stable storage: it survives a crash
// and the clean restart that follows, like data a process writes to disk in
// the crash-recovery model (Raft's currentTerm, votedFor and log). A write is
// durable as soon as Set returns, i.e. before the messages of the handler
// are sent. Everything else a node holds is lost at a crash.
func NewStableKey[T any](name string) Key[T] {
	k := NewKey[T](name)
	k.stable = true
	return k
}

// NewStableKeyWith is NewStableKey with an initial value (see NewKeyWith).
func NewStableKeyWith[T any](name string, init func() T) Key[T] {
	k := NewKeyWith(name, init)
	k.stable = true
	return k
}

// Name returns the name of the variable.
func (k Key[T]) Name() string { return k.name }

// Stable reports whether the variable is on stable storage.
func (k Key[T]) Stable() bool { return k.stable }

// StateReader is something whose state variables can be read: a *Node in a
// handler, a NodeView in an oracle.
type StateReader interface {
	lookup(key string) (any, bool)
	lookupStable(key string) (any, bool)
}

// Get returns the value of the variable. If it was never set, Get returns
// the initial value (NewKeyWith) or the zero value of T (NewKey); on a node,
// the initial value is stored, so that updates in place are kept.
func (k Key[T]) Get(r StateReader) T {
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
func (k Key[T]) Set(n *Node, v T) { k.store(n, v) }

func (k Key[T]) store(n *Node, v T) {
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
func (k Key[T]) Has(r StateReader) bool {
	if k.stable {
		_, ok := r.lookupStable(k.name)
		return ok
	}
	_, ok := r.lookup(k.name)
	return ok
}
