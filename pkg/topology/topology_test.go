package topology

import (
	"slices"
	"testing"

	"github.com/lillo/diasim/pkg/core"
)

// stored builds the full mesh link by link, as FullMesh did when it stored
// its links.
func stored(nodes core.Nodes) *Graph {
	g := New()
	ids := nodes.All()
	for i := range ids {
		for j := i + 1; j < len(ids); j++ {
			g.AddBiEdge(ids[i], ids[j])
		}
	}
	return g
}

// same reports whether two topologies have the same links, in the same
// order, over ids (and none to an ID outside them).
func same(t *testing.T, name string, a, b core.TopologyReader, ids []core.NodeID) {
	t.Helper()
	outside := ids[len(ids)-1] + 1
	for _, x := range append(slices.Clone(ids), outside) {
		if a.Degree(x) != b.Degree(x) {
			t.Fatalf("%s: degree of %d: %d and %d", name, x, a.Degree(x), b.Degree(x))
		}
		for i := range a.Degree(x) {
			if a.Neighbor(x, i) != b.Neighbor(x, i) {
				t.Fatalf("%s: neighbour %d of %d: %d and %d", name, i, x, a.Neighbor(x, i), b.Neighbor(x, i))
			}
		}
		for _, y := range append(slices.Clone(ids), outside) {
			if a.HasEdge(x, y) != b.HasEdge(x, y) {
				t.Fatalf("%s: link %d→%d: %v and %v", name, x, y, a.HasEdge(x, y), b.HasEdge(x, y))
			}
		}
	}
}

// The full mesh computes the links a stored mesh has, in the same order,
// for sizes on both sides of the threshold of the sets; adding a link to
// it stores the others first.
func TestFullMesh(t *testing.T) {
	for _, n := range []int{1, 2, 3, 17, 18, 40} {
		nodes := core.Numbered("N", n)
		ids := nodes.All()
		mesh, want := FullMesh(nodes), stored(nodes)
		same(t, "computed", mesh, want, ids)
		// A stored mesh of one node has no links, hence no nodes; the
		// computed one lists its node.
		if n > 1 && !slices.Equal(mesh.Nodes(), want.Nodes()) {
			t.Fatalf("n=%d: nodes %v, want %v", n, mesh.Nodes(), want.Nodes())
		}
		mesh.AddEdge(ids[0], ids[0]) // a self-loop: a link the mesh has not
		want.AddEdge(ids[0], ids[0])
		same(t, "stored", mesh, want, ids)
	}
}

// Links are kept in insertion order, without duplicates, also past the
// degree at which a node keeps a set.
func TestGraphLinks(t *testing.T) {
	g := New()
	var want []core.NodeID
	for _, to := range []core.NodeID{5, 3, 9, 3, 1, 5} {
		g.AddEdge(2, to)
		if !slices.Contains(want, to) {
			want = append(want, to)
		}
	}
	for to := core.NodeID(10); to < 40; to++ {
		g.AddEdge(2, to)
		g.AddEdge(2, to)
		want = append(want, to)
	}
	if got := slices.Collect(g.Neighbors(2)); !slices.Equal(got, want) {
		t.Fatalf("links %v, want %v", got, want)
	}
	for to := core.NodeID(0); to < 45; to++ {
		if g.HasEdge(2, to) != slices.Contains(want, to) {
			t.Errorf("HasEdge(2, %d) = %v", to, g.HasEdge(2, to))
		}
	}
	if g.HasEdge(5, 2) || g.Degree(99) != 0 || g.HasEdge(99, 2) {
		t.Error("links that were not added")
	}
}

// degrees returns the degree of every node, in order.
func degrees(g *Graph, nodes core.Nodes) []int {
	var out []int
	for _, id := range nodes.All() {
		out = append(out, g.Degree(id))
	}
	return out
}

func TestGenerators(t *testing.T) {
	nodes := core.Numbered("N", 12)
	ids := nodes.All()

	star := Star(nodes)
	if star.Degree(ids[0]) != 11 || star.Degree(ids[5]) != 1 || !star.HasEdge(ids[7], ids[0]) {
		t.Errorf("star: degrees %v", degrees(star, nodes))
	}

	tree := Tree(nodes, 3) // N0; N1..N3; N4..N12 under N1..N3
	if !tree.HasEdge(ids[0], ids[3]) || !tree.HasEdge(ids[4], ids[1]) || !tree.HasEdge(ids[11], ids[3]) ||
		tree.HasEdge(ids[4], ids[0]) {
		t.Errorf("tree: wrong parents, degrees %v", degrees(tree, nodes))
	}

	grid := Grid(nodes, 4) // 3 rows of 4
	if got := degrees(grid, nodes); !slices.Equal(got, []int{2, 3, 3, 2, 3, 4, 4, 3, 2, 3, 3, 2}) {
		t.Errorf("grid: degrees %v", got)
	}
	torus := Torus(nodes, 4)
	for _, id := range ids {
		if torus.Degree(id) != 4 {
			t.Fatalf("torus: degrees %v", degrees(torus, nodes))
		}
	}
	if !torus.HasEdge(ids[0], ids[3]) || !torus.HasEdge(ids[0], ids[8]) {
		t.Error("torus: borders not joined")
	}

	big := core.Numbered("N", 2000)
	a, b := Random(big, Seed(3)), Random(big, Seed(3))
	same(t, "random, same seed", a, b, big.All())
	total := 0
	for _, id := range big.All() {
		if a.Degree(id) < 2 || !a.HasEdge(id, big.At((big.Index(id)+1)%2000)) {
			t.Fatalf("random: %d is not on the ring", id)
		}
		total += a.Degree(id)
	}
	if avg := float64(total) / 2000; avg < 7.5 || avg > 8 {
		t.Errorf("random: average degree %.2f, want about 8", avg)
	}
	if c := Random(big, Seed(4)); c.Degree(big.At(0)) == a.Degree(big.At(0)) && c.Neighbor(big.At(0), 2) == a.Neighbor(big.At(0), 2) {
		t.Error("random: seeds 3 and 4 give the same links")
	}
	loose := Random(big, Degree(4), Connected(false))
	total = 0
	for _, id := range big.All() {
		total += loose.Degree(id)
	}
	if avg := float64(total) / 2000; avg < 3.5 || avg > 4 {
		t.Errorf("random, not connected: average degree %.2f, want about 4", avg)
	}
}
