package core

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// NodeID identifies a node of a run. People see nodes by name (Nodes.Name);
// the simulator and the algorithms work with IDs, which are small integers
// and index slices instead of maps. Get them from Nodes (ID, IDs, All):
// their values are not part of the API.
//
// The zero value is NoNode, so that a NodeID variable, field or map entry
// that was never set means "no node", not some node.
type NodeID int

// NoNode is "no node", the zero value of NodeID: the leader a node does not
// know yet, the node of a record the simulator produces itself.
const NoNode NodeID = 0

// Nodes are the nodes of a run, by name: the table between names, which the
// user chooses and the trace prints, and IDs, which the simulator uses. The
// order in which the nodes are given is also the order in which
// simultaneous events of different nodes are processed.
//
//	nodes := core.NewNodes("A", "B", "C")
//	b := nodes.ID("B")
//	nodes.Name(b) // "B"
//
//	nodes := core.Numbered("N", 1000) // N0 ... N999
//
// A Nodes value is read-only once built and can be shared.
type Nodes struct {
	names []string
	ids   map[string]NodeID
}

// NewNodes returns the nodes with the given names, in that order. A name
// that is empty or given twice is a programming error, and panics.
func NewNodes(names ...string) Nodes {
	ns := Nodes{names: make([]string, len(names)), ids: make(map[string]NodeID, len(names))}
	for i, name := range names {
		if name == "" {
			panic(fmt.Sprintf("core.NewNodes: node %d has an empty name", i))
		}
		if _, dup := ns.ids[name]; dup {
			panic(fmt.Sprintf("core.NewNodes: name %q given twice", name))
		}
		ns.names[i] = name
		ns.ids[name] = NodeID(i + 1)
	}
	return ns
}

// Numbered returns n nodes named prefix0 ... prefix(n-1): Numbered("N", 3)
// is N0, N1, N2.
func Numbered(prefix string, n int) Nodes {
	names := make([]string, n)
	for i := range names {
		names[i] = prefix + strconv.Itoa(i)
	}
	return NewNodes(names...)
}

// Len returns the number of nodes.
func (ns Nodes) Len() int { return len(ns.names) }

// ID returns the ID of the node with the given name. An unknown name is a
// programming error, and panics; Lookup reports it instead.
func (ns Nodes) ID(name string) NodeID {
	id, ok := ns.Lookup(name)
	if !ok {
		panic(fmt.Sprintf("core: no node named %q", name))
	}
	return id
}

// Lookup returns the ID of the node with the given name, and whether there
// is one.
func (ns Nodes) Lookup(name string) (NodeID, bool) {
	id, ok := ns.ids[name]
	return id, ok
}

// IDs returns the IDs of the nodes with the given names, in that order.
func (ns Nodes) IDs(names ...string) []NodeID {
	ids := make([]NodeID, len(names))
	for i, name := range names {
		ids[i] = ns.ID(name)
	}
	return ids
}

// Name returns the name of node id: "-" for NoNode, and "#<id>" for an ID
// outside the table, so that printing never fails.
func (ns Nodes) Name(id NodeID) string {
	switch {
	case id == NoNode:
		return "-"
	case !ns.Has(id):
		return "#" + strconv.Itoa(int(id))
	}
	return ns.names[id-1]
}

// Names returns the names of the nodes, in ID order.
func (ns Nodes) Names() []string { return append([]string(nil), ns.names...) }

// All returns the IDs of all the nodes, in the order they were given.
func (ns Nodes) All() []NodeID {
	ids := make([]NodeID, len(ns.names))
	for i := range ids {
		ids[i] = NodeID(i + 1)
	}
	return ids
}

// Index returns the position of node id in the order the nodes were given
// (from 0), or -1 if it is not one of them; At is its inverse.
func (ns Nodes) Index(id NodeID) int {
	if !ns.Has(id) {
		return -1
	}
	return int(id) - 1
}

// At returns the node in position i, 0 <= i < Len(), in the order the nodes
// were given.
func (ns Nodes) At(i int) NodeID { return NodeID(i + 1) }

// Has reports whether id is the ID of one of the nodes.
func (ns Nodes) Has(id NodeID) bool { return id >= 1 && int(id) <= len(ns.names) }

// Equal reports whether the two tables have the same names in the same
// order.
func (ns Nodes) Equal(other Nodes) bool {
	if len(ns.names) != len(other.names) {
		return false
	}
	for i, name := range ns.names {
		if other.names[i] != name {
			return false
		}
	}
	return true
}

// Msg prints a message as sender#position, with the sender's name: N3#7.
func (ns Nodes) Msg(m MsgID) string {
	if m.Seq == 0 {
		return ""
	}
	return ns.Name(m.From) + "#" + strconv.FormatInt(m.Seq, 10)
}

// Describer is implemented by values that print nodes and want them by
// name, such as the messages of an algorithm: the trace prints them with
// Describe instead of fmt. Without it, Sprint prints node IDs as names
// anyway, but in the form of fmt's %v.
//
//	func (m RequestVote) Describe(ns core.Nodes) string {
//		return fmt.Sprintf("RequestVote(term=%d,cand=%s)", m.Term, ns.Name(m.Candidate))
//	}
type Describer interface {
	Describe(ns Nodes) string
}

var (
	nodeIDType    = reflect.TypeFor[NodeID]()
	describerType = reflect.TypeFor[Describer]()
	stringerType  = reflect.TypeFor[fmt.Stringer]()
	hasNodeIDs    sync.Map // reflect.Type -> bool
)

// Sprint formats v as fmt.Sprint does, with the node IDs it contains
// replaced by their names: a NodeID, or a slice, map or struct whose type
// holds NodeIDs (a NodeID inside a field of type any is printed as a
// number). A Describer prints itself with Describe, a fmt.Stringer with
// String. The trace prints payloads and output values with it.
func (ns Nodes) Sprint(v any) string {
	switch v := v.(type) {
	case nil:
		return fmt.Sprint(v)
	case string:
		return v // the common payload, printed as itself
	case Describer:
		return v.Describe(ns)
	case fmt.Formatter, error:
		// fmt prints these with Format or Error, below
	case fmt.Stringer:
		// what fmt does, without its machinery; a nil pointer is left to
		// fmt, which prints it as <nil> if String panics
		if r := reflect.ValueOf(v); r.Kind() != reflect.Pointer || !r.IsNil() {
			return v.String()
		}
	}
	var b strings.Builder
	ns.sprint(&b, reflect.ValueOf(v), true)
	return b.String()
}

func (ns Nodes) sprint(b *strings.Builder, r reflect.Value, top bool) {
	t := r.Type()
	switch {
	case t == nodeIDType:
		b.WriteString(ns.Name(NodeID(r.Int())))
		return
	case t.Implements(describerType) && r.CanInterface():
		b.WriteString(r.Interface().(Describer).Describe(ns))
		return
	case t.Implements(stringerType) || !containsNodeIDs(t) || !r.CanInterface():
		if r.CanInterface() {
			fmt.Fprint(b, r.Interface())
		} else {
			fmt.Fprint(b, r)
		}
		return
	}
	switch r.Kind() {
	case reflect.Pointer:
		if r.IsNil() {
			b.WriteString("<nil>")
			return
		}
		if top {
			b.WriteByte('&')
		}
		ns.sprint(b, r.Elem(), false)
	case reflect.Interface:
		if r.IsNil() {
			b.WriteString("<nil>")
			return
		}
		ns.sprint(b, r.Elem(), false)
	case reflect.Slice, reflect.Array:
		b.WriteByte('[')
		for i := range r.Len() {
			if i > 0 {
				b.WriteByte(' ')
			}
			ns.sprint(b, r.Index(i), false)
		}
		b.WriteByte(']')
	case reflect.Map:
		keys := r.MapKeys()
		entries := make([][2]string, len(keys))
		for i, k := range keys {
			entries[i] = [2]string{ns.Sprint(k.Interface()), ns.Sprint(r.MapIndex(k).Interface())}
		}
		slices.SortFunc(entries, func(a, b [2]string) int { return strings.Compare(a[0], b[0]) })
		b.WriteString("map[")
		for i, e := range entries {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(e[0] + ":" + e[1])
		}
		b.WriteByte(']')
	case reflect.Struct:
		b.WriteByte('{')
		for i := range r.NumField() {
			if i > 0 {
				b.WriteByte(' ')
			}
			ns.sprint(b, r.Field(i), false)
		}
		b.WriteByte('}')
	default:
		fmt.Fprint(b, r.Interface())
	}
}

// containsNodeIDs reports whether values of type t can hold a NodeID.
func containsNodeIDs(t reflect.Type) bool {
	if v, ok := hasNodeIDs.Load(t); ok {
		return v.(bool)
	}
	hasNodeIDs.Store(t, false) // recursive types: assume not, while visiting
	has := false
	switch {
	case t == nodeIDType:
		has = true
	case t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array:
		has = containsNodeIDs(t.Elem())
	case t.Kind() == reflect.Map:
		has = containsNodeIDs(t.Key()) || containsNodeIDs(t.Elem())
	case t.Kind() == reflect.Struct:
		for i := range t.NumField() {
			if containsNodeIDs(t.Field(i).Type) {
				has = true
				break
			}
		}
	}
	hasNodeIDs.Store(t, has)
	return has
}
