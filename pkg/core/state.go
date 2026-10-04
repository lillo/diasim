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
	name string
	init func() T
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

// Name returns the name of the variable.
func (k Key[T]) Name() string { return k.name }

// StateReader is something whose state variables can be read: a *Node in a
// handler, a NodeView in an oracle.
type StateReader interface {
	lookup(key string) (any, bool)
}

// Get returns the value of the variable. If it was never set, Get returns
// the initial value (NewKeyWith) or the zero value of T (NewKey); on a node,
// the initial value is stored, so that updates in place are kept.
func (k Key[T]) Get(r StateReader) T {
	if v, ok := r.lookup(k.name); ok {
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
			n.state[k.name] = v
		}
	}
	return v
}

// Set sets the value of the variable.
func (k Key[T]) Set(n *Node, v T) { n.state[k.name] = v }

// Has reports whether the variable has a value (it was set, or read with an
// initial value).
func (k Key[T]) Has(r StateReader) bool {
	_, ok := r.lookup(k.name)
	return ok
}
