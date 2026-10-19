// Package topology builds the communication graphs of DIASIM: which nodes
// can send to which (SimConfig.Topology, read by the simulator through
// core.TopologyReader).
//
// A Graph is directed; AddBiEdge adds a link in both directions. Ring, Line
// and FullMesh build the common topologies over the nodes of a run:
//
//	nodes := core.Numbered("N", 8)
//	cfg := core.SimConfig{Nodes: nodes, Topology: topology.Ring(nodes), ...}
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

// Graph is a directed communication graph. Its zero value is not usable:
// create one with New.
type Graph struct {
	edges   map[core.NodeID][]core.NodeID
	edgeSet map[[2]core.NodeID]struct{}
	order   []core.NodeID // insertion order, so that Nodes() is deterministic
}

// New returns an empty graph.
func New() *Graph {
	return &Graph{
		edges:   make(map[core.NodeID][]core.NodeID),
		edgeSet: make(map[[2]core.NodeID]struct{}),
	}
}

// AddNode adds a node without links (nothing if it is already there).
func (g *Graph) AddNode(id core.NodeID) {
	if _, ok := g.edges[id]; !ok {
		g.edges[id] = nil
		g.order = append(g.order, id)
	}
}

// AddEdge adds a link from one node to another, adding the nodes if needed
// (nothing if the link is already there).
func (g *Graph) AddEdge(from, to core.NodeID) {
	g.AddNode(from)
	g.AddNode(to)
	key := [2]core.NodeID{from, to}
	if _, exists := g.edgeSet[key]; !exists {
		g.edges[from] = append(g.edges[from], to)
		g.edgeSet[key] = struct{}{}
	}
}

// AddBiEdge adds a link in both directions between a and b.
func (g *Graph) AddBiEdge(a, b core.NodeID) {
	g.AddEdge(a, b)
	g.AddEdge(b, a)
}

// Nodes returns the nodes in insertion order.
func (g *Graph) Nodes() []core.NodeID {
	ids := make([]core.NodeID, len(g.order))
	copy(ids, g.order)
	return ids
}

// Neighbors yields the nodes id has a link to, in the order the links were
// added.
func (g *Graph) Neighbors(id core.NodeID) iter.Seq[core.NodeID] {
	return slices.Values(g.edges[id])
}

// Degree returns the number of links from id.
func (g *Graph) Degree(id core.NodeID) int { return len(g.edges[id]) }

// Neighbor returns the i-th node id has a link to, in the order the links
// were added.
func (g *Graph) Neighbor(id core.NodeID, i int) core.NodeID { return g.edges[id][i] }

// HasEdge reports whether there is a link from one node to the other.
func (g *Graph) HasEdge(from, to core.NodeID) bool {
	_, ok := g.edgeSet[[2]core.NodeID{from, to}]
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

// FullMesh connects every node to every other.
func FullMesh(nodes core.Nodes) *Graph {
	ids := nodes.All()
	g := New()
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			g.AddBiEdge(ids[i], ids[j])
		}
	}
	return g
}
