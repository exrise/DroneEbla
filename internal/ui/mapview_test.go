package ui

import "testing"

// Рёбра фронта связываются в одну цепочку, а лесенка выравнивается без потери концов.
func TestSmoothFrontLine(t *testing.T) {
	// Лесенка из четырёх рёбер: вершины на сетке 10×10.
	edges := [][2]int{{0, 1}, {1, 11}, {12, 11}, {12, 22}}
	chains := chainEdges(edges)
	if len(chains) != 1 || len(chains[0]) != 5 {
		t.Fatalf("цепочки: %v", chains)
	}
	pts := smoothLine([][2]float32{{0, 0}, {1, 0}, {1, 1}, {2, 1}, {2, 2}})
	if pts[0] != [2]float32{0, 0} || pts[len(pts)-1] != [2]float32{2, 2} {
		t.Fatalf("концы сместились: %v", pts)
	}
	for _, p := range pts[2 : len(pts)-2] {
		if d := p[0] - p[1]; d < 0 || d > 0.8 {
			t.Fatalf("лесенка не выровнена: %v", p)
		}
	}
	ring := smoothLine([][2]float32{{0, 0}, {1, 0}, {1, 1}, {0, 1}, {0, 0}})
	if ring[0] != ring[len(ring)-1] {
		t.Fatal("кольцо разомкнулось")
	}
}
