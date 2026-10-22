package topology

import (
	"fmt"
	"math/rand/v2"

	"github.com/lillo/diasim/pkg/core"
)

// The generators below build common topologies over the nodes of a run, in
// the order of its Nodes. Every link goes both ways.

// Star links the first node to every other: the center and its leaves.
func Star(nodes core.Nodes) *Graph {
	g := New()
	ids := nodes.All()
	for _, id := range ids {
		g.AddNode(id)
	}
	for _, leaf := range ids[min(1, len(ids)):] {
		g.AddBiEdge(ids[0], leaf)
	}
	return g
}

// Tree is the complete tree of the given arity (at least 1) in which the
// i-th node (from 0) is the parent of nodes arity*i+1 ... arity*i+arity: the
// first node is the root, and the tree is filled level by level.
func Tree(nodes core.Nodes, arity int) *Graph {
	if arity < 1 {
		panic(fmt.Sprintf("topology.Tree: arity %d < 1", arity))
	}
	g := New()
	ids := nodes.All()
	for _, id := range ids {
		g.AddNode(id)
	}
	for i := 1; i < len(ids); i++ {
		g.AddBiEdge(ids[(i-1)/arity], ids[i])
	}
	return g
}

// Grid places the nodes row by row on a grid of the given number of
// columns, and links each to the nodes above, below, left and right of it.
// The last row may be shorter.
func Grid(nodes core.Nodes, cols int) *Graph { return grid(nodes, cols, false) }

// Torus is Grid with the borders joined: the last column to the first, the
// last row to the first. The number of nodes must be a multiple of cols.
func Torus(nodes core.Nodes, cols int) *Graph {
	if cols < 1 || nodes.Len()%cols != 0 {
		panic(fmt.Sprintf("topology.Torus: %d nodes do not fill rows of %d", nodes.Len(), cols))
	}
	return grid(nodes, cols, true)
}

func grid(nodes core.Nodes, cols int, wrap bool) *Graph {
	if cols < 1 {
		panic(fmt.Sprintf("topology.Grid: %d columns", cols))
	}
	g := New()
	ids := nodes.All()
	n := len(ids)
	rows := (n + cols - 1) / cols
	for _, id := range ids {
		g.AddNode(id)
	}
	at := func(r, c int) (core.NodeID, bool) {
		if wrap {
			r, c = (r+rows)%rows, (c+cols)%cols
		}
		i := r*cols + c
		if r < 0 || c < 0 || c >= cols || i >= n {
			return core.NoNode, false
		}
		return ids[i], true
	}
	for i, id := range ids {
		r, c := i/cols, i%cols
		if right, ok := at(r, c+1); ok && right != id {
			g.AddBiEdge(id, right)
		}
		if down, ok := at(r+1, c); ok && down != id {
			g.AddBiEdge(id, down)
		}
	}
	return g
}

// RandomOption configures Random.
type RandomOption func(*randomConfig)

type randomConfig struct {
	degree    int
	seed      int64
	connected bool
}

// Degree sets the average degree Random aims at (default 8): each node
// draws degree/2 links to random others, so that, with links going both
// ways, a node has about degree neighbours (a few less, when two draws
// coincide).
func Degree(d int) RandomOption { return func(c *randomConfig) { c.degree = d } }

// Seed sets the seed of the draws (default 1): the same seed, the same
// graph.
func Seed(s int64) RandomOption { return func(c *randomConfig) { c.seed = s } }

// Connected makes the graph connected (the default): the nodes are first
// joined in a ring, which accounts for 2 of the degree.
func Connected(on bool) RandomOption { return func(c *randomConfig) { c.connected = on } }

// Random is a random sparse graph, reproducible from its seed:
//
//	topology.Random(nodes)                                  // degree about 8, connected
//	topology.Random(nodes, topology.Degree(4), topology.Seed(7))
//
// With Connected (the default) it is a ring plus (degree-2)/2 random links
// per node; without, degree/2 random links per node.
//
// The graph depends on its own seed (default 1), not on the seed of the
// runs: the replications of a campaign run on the same graph unless Build
// passes a seed that varies, e.g. topology.Seed(int64(s.Int("graph"))) with
// a parameter "graph".
func Random(nodes core.Nodes, opts ...RandomOption) *Graph {
	c := randomConfig{degree: 8, seed: 1, connected: true}
	for _, o := range opts {
		o(&c)
	}
	ids := nodes.All()
	var g *Graph
	draws := c.degree / 2
	if c.connected {
		g = Ring(nodes)
		draws = (c.degree - 2) / 2
	} else {
		g = New()
		for _, id := range ids {
			g.AddNode(id)
		}
	}
	r := rand.New(rand.NewPCG(uint64(c.seed), 0x5ca1e))
	for _, a := range ids {
		for range draws {
			if b := ids[r.IntN(len(ids))]; b != a {
				g.AddBiEdge(a, b)
			}
		}
	}
	return g
}
