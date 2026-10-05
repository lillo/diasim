package topology

import "diasim/pkg/core"

type Graph struct {
	edges   map[core.NodeID][]core.NodeID
	edgeSet map[[2]core.NodeID]struct{}
	order   []core.NodeID // insertion order, so that Nodes() is deterministic
}

func New() *Graph {
	return &Graph{
		edges:   make(map[core.NodeID][]core.NodeID),
		edgeSet: make(map[[2]core.NodeID]struct{}),
	}
}

func (g *Graph) AddNode(id core.NodeID) {
	if _, ok := g.edges[id]; !ok {
		g.edges[id] = nil
		g.order = append(g.order, id)
	}
}

func (g *Graph) AddEdge(from, to core.NodeID) {
	g.AddNode(from)
	g.AddNode(to)
	key := [2]core.NodeID{from, to}
	if _, exists := g.edgeSet[key]; !exists {
		g.edges[from] = append(g.edges[from], to)
		g.edgeSet[key] = struct{}{}
	}
}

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

func (g *Graph) Neighbors(id core.NodeID) []core.NodeID {
	return g.edges[id]
}

func (g *Graph) HasEdge(from, to core.NodeID) bool {
	_, ok := g.edgeSet[[2]core.NodeID{from, to}]
	return ok
}

// Ring connects each node to the next one, and the last to the first.
func Ring(ids []core.NodeID) *Graph {
	g := New()
	k := len(ids)
	for i := 0; i < k; i++ {
		g.AddBiEdge(ids[i], ids[(i+1)%k])
	}
	return g
}

// Line connects each node to the next one: a path, whose first and last
// nodes have one neighbour.
func Line(ids []core.NodeID) *Graph {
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
func FullMesh(ids []core.NodeID) *Graph {
	g := New()
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			g.AddBiEdge(ids[i], ids[j])
		}
	}
	return g
}
