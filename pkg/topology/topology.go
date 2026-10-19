// Package topology builds the communication graphs of DIASIM: which nodes
// can send to which (SimConfig.Topology, read by the simulator through
// core.TopologyReader).
//
// A Graph is directed; AddBiEdge adds a link in both directions. Ring, Line
// and FullMesh build the common topologies over the nodes of a run (a full
// mesh is computed, not stored):
//
//	nodes := core.Numbered("N", 8)
//	cfg := core.SimConfig{Nodes: nodes, Topology: topology.Ring(nodes), ...}
//
// Star, Tree, Grid, Torus and Random generate other common topologies;
// Random takes options:
//
//	topology.Random(nodes, topology.Degree(4), topology.Seed(7))
//
// A custom graph names its nodes by ID:
//
//	g := topology.New()
//	g.AddBiEdge(nodes.ID("N0"), nodes.ID("N3"))
//
// A node's neighbours (Node.Neighbors, the targets of Node.Broadcast) are
// its outgoing links, in the order they were added: the order is part of the
// configuration, so runs are reproducible.
package topology

import (
	"iter"
	"slices"

	"github.com/lillo/diasim/pkg/core"
)

// setAbove is the degree above which a node keeps the set of its
// neighbours, so that HasEdge does not scan a long list.
const setAbove = 16

// Graph is a directed communication graph. Its zero value is an empty
// graph; New returns one too.
//
// The links of a node are a list indexed by its ID, so that reading them
// costs no lookup; HasEdge scans the list of a node with few links, and uses
// a set for a node with many. A full mesh (FullMesh) stores no links at all
// until one is added to it.
type Graph struct {
	mesh  *core.Nodes                // a full mesh over these nodes, computed (FullMesh)
	adj   [][]core.NodeID            // by ID: the links, in insertion order
	sets  []map[core.NodeID]struct{} // by ID: the links as a set, for nodes of high degree
	known []bool                     // by ID: the node was added
	order []core.NodeID              // insertion order, so that Nodes() is deterministic
}

// New returns an empty graph.
func New() *Graph { return &Graph{} }

// grow makes room for node id.
func (g *Graph) grow(id core.NodeID) {
	if n := int(id) + 1; n > len(g.adj) {
		g.adj = slices.Grow(g.adj, n-len(g.adj))[:n]
		g.sets = slices.Grow(g.sets, n-len(g.sets))[:n]
		g.known = slices.Grow(g.known, n-len(g.known))[:n]
	}
}

// AddNode adds a node without links (nothing if it is already there).
func (g *Graph) AddNode(id core.NodeID) {
	g.materialize()
	g.grow(id)
	if !g.known[id] {
		g.known[id] = true
		g.order = append(g.order, id)
	}
}

// AddEdge adds a link from one node to another, adding the nodes if needed
// (nothing if the link is already there).
func (g *Graph) AddEdge(from, to core.NodeID) {
	g.AddNode(from)
	g.AddNode(to)
	if g.HasEdge(from, to) {
		return
	}
	g.adj[from] = append(g.adj[from], to)
	switch d := len(g.adj[from]); {
	case d == setAbove+1: // the list became long: build the set
		g.sets[from] = make(map[core.NodeID]struct{}, 2*d)
		for _, nb := range g.adj[from] {
			g.sets[from][nb] = struct{}{}
		}
	case d > setAbove+1:
		g.sets[from][to] = struct{}{}
	}
}

// AddBiEdge adds a link in both directions between a and b.
func (g *Graph) AddBiEdge(a, b core.NodeID) {
	g.AddEdge(a, b)
	g.AddEdge(b, a)
}

// Nodes returns the nodes in insertion order.
func (g *Graph) Nodes() []core.NodeID {
	if g.mesh != nil {
		return g.mesh.All()
	}
	return slices.Clone(g.order)
}

// Neighbors yields the nodes id has a link to, in the order the links were
// added.
func (g *Graph) Neighbors(id core.NodeID) iter.Seq[core.NodeID] {
	return func(yield func(core.NodeID) bool) {
		for i := range g.Degree(id) {
			if !yield(g.Neighbor(id, i)) {
				return
			}
		}
	}
}

// Degree returns the number of links from id.
func (g *Graph) Degree(id core.NodeID) int {
	if g.mesh != nil {
		if !g.mesh.Has(id) {
			return 0
		}
		return g.mesh.Len() - 1
	}
	if id < 0 || int(id) >= len(g.adj) {
		return 0
	}
	return len(g.adj[id])
}

// Neighbor returns the i-th node id has a link to, 0 <= i < Degree(id), in
// the order the links were added.
func (g *Graph) Neighbor(id core.NodeID, i int) core.NodeID {
	if g.mesh != nil {
		if i >= g.mesh.Index(id) {
			i++ // skip the node itself
		}
		return g.mesh.At(i)
	}
	return g.adj[id][i]
}

// HasEdge reports whether there is a link from one node to the other.
func (g *Graph) HasEdge(from, to core.NodeID) bool {
	if g.mesh != nil {
		return from != to && g.mesh.Has(from) && g.mesh.Has(to)
	}
	if from < 0 || int(from) >= len(g.adj) {
		return false
	}
	if l := g.adj[from]; len(l) <= setAbove {
		return slices.Contains(l, to)
	}
	_, ok := g.sets[from][to]
	return ok
}

// Ring connects each node to the next one, and the last to the first.
func Ring(nodes core.Nodes) *Graph {
	ids := nodes.All()
	g := New()
	k := len(ids)
	for i := 0; i < k; i++ {
		g.AddBiEdge(ids[i], ids[(i+1)%k])
	}
	return g
}

// Line connects each node to the next one: a path, whose first and last
// nodes have one neighbour.
func Line(nodes core.Nodes) *Graph {
	ids := nodes.All()
	g := New()
	for _, id := range ids {
		g.AddNode(id)
	}
	for i := 0; i+1 < len(ids); i++ {
		g.AddBiEdge(ids[i], ids[i+1])
	}
	return g
}

// FullMesh connects every node to every other. The graph does not store
// its n(n-1) links but computes them, the neighbours of a node being the
// other nodes in the order of the run's Nodes, until a node or a link is
// added to it.
func FullMesh(nodes core.Nodes) *Graph { return &Graph{mesh: &nodes} }

// materialize turns a full mesh into a stored graph, before it is changed.
func (g *Graph) materialize() {
	if g.mesh == nil {
		return
	}
	ids := g.mesh.All()
	g.mesh = nil
	for _, id := range ids {
		g.AddNode(id)
	}
	for _, a := range ids {
		for _, b := range ids {
			if a != b {
				g.AddEdge(a, b)
			}
		}
	}
}
