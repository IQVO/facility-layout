package travel_test

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/facility-layout/internal/domain/travel"
)

const propEps = 1e-9

type propZone struct {
	aisles []travel.AisleGeom
	cross  []travel.CrossAisleRef
	pitch  travel.Pitch
	graph  travel.Graph
}

// propDrawZone draws a small zone: 1..4 aisles of 1..6 distinct bays (some one-way, some with a centreline),
// and cross-aisle links at bays the two aisles may or may not share.
func propDrawZone(t *rapid.T, allTwoWay bool) propZone {
	z := propZone{pitch: travel.Pitch{
		BayPitchM:   rapid.Float64Range(0.1, 5).Draw(t, "bayPitch"),
		LevelPitchM: rapid.Float64Range(0.1, 5).Draw(t, "levelPitch"),
	}}
	bayNames := []string{"01", "02", "03", "04", "05", "06", "07"}
	for i := 0; i < rapid.IntRange(1, 4).Draw(t, "aisles"); i++ {
		bays := rapid.SliceOfNDistinct(rapid.SampledFrom(bayNames), 1, 6, func(s string) string { return s }).Draw(t, "bays")
		a := travel.AisleGeom{AisleID: fmt.Sprintf("WH1-STOR-AMB-A%02d", i), Bays: bays}
		a.OneWay = !allTwoWay && rapid.Bool().Draw(t, "oneWay")
		if rapid.Bool().Draw(t, "hasCentreline") {
			a.CentrelineM = rapid.Float64Range(0.5, 60).Draw(t, "centreline")
		}
		z.aisles = append(z.aisles, a)
	}
	for i := 0; i < rapid.IntRange(0, 4).Draw(t, "cross"); i++ {
		z.cross = append(z.cross, travel.CrossAisleRef{
			FromAisleID: rapid.SampledFrom(z.aisles).Draw(t, "from").AisleID,
			ToAisleID:   rapid.SampledFrom(z.aisles).Draw(t, "to").AisleID,
			AtBay:       rapid.SampledFrom(bayNames).Draw(t, "at"),
		})
	}
	z.graph = travel.Build(z.aisles, z.cross, z.pitch)
	return z
}

// propAllPairs is an independent shortest-path oracle: Floyd-Warshall over the graph's own directed edges.
func propAllPairs(g travel.Graph) (map[travel.Node]int, [][]float64) {
	nodes := g.AllNodes()
	index := make(map[travel.Node]int, len(nodes))
	for i, n := range nodes {
		index[n] = i
	}
	d := make([][]float64, len(nodes))
	for i := range d {
		d[i] = make([]float64, len(nodes))
		for j := range d[i] {
			if i != j {
				d[i][j] = math.Inf(1)
			}
		}
	}
	for _, e := range g.AllEdges() {
		if i, j := index[e.From], index[e.To]; e.MetresM < d[i][j] {
			d[i][j] = e.MetresM
		}
	}
	for k := range d {
		for i := range d {
			for j := range d {
				if d[i][k]+d[k][j] < d[i][j] {
					d[i][j] = d[i][k] + d[k][j]
				}
			}
		}
	}
	return index, d
}

// propEdges indexes the cheapest directed edge between each pair of waypoints and whether it is estimated.
func propEdges(g travel.Graph) (metres map[[2]travel.Node]float64, estimated map[[2]travel.Node]bool) {
	metres, estimated = map[[2]travel.Node]float64{}, map[[2]travel.Node]bool{}
	for _, e := range g.AllEdges() {
		k := [2]travel.Node{e.From, e.To}
		if m, ok := metres[k]; !ok || e.MetresM < m {
			metres[k], estimated[k] = e.MetresM, e.Estimated
		}
	}
	return metres, estimated
}

// propCheckRoute checks a route against the edges it claims to walk.
func propCheckRoute(t *rapid.T, g travel.Graph, route travel.Route, from, to travel.Node) {
	if len(route.Nodes) == 0 || route.Nodes[0] != from || route.Nodes[len(route.Nodes)-1] != to {
		t.Fatalf("route %v does not run from %v to %v", route.Nodes, from, to)
	}
	edgeMetres, edgeEstimated := propEdges(g)
	sum, estimated := 0.0, false
	for i := 1; i < len(route.Nodes); i++ {
		k := [2]travel.Node{route.Nodes[i-1], route.Nodes[i]}
		m, ok := edgeMetres[k]
		if !ok {
			t.Fatalf("route walks %v -> %v, which is not an edge", route.Nodes[i-1], route.Nodes[i])
		}
		sum += m
		estimated = estimated || edgeEstimated[k]
	}
	if route.Estimated != estimated {
		t.Fatalf("route %v reports estimated=%v, its edges say %v", route.Nodes, route.Estimated, estimated)
	}
	if math.Abs(sum-route.MetresM) > propEps*(1+sum) {
		t.Fatalf("route length %v, its edges sum to %v", route.MetresM, sum)
	}
}

// TestDistanceIsTheShortestRouteProp: for every pair of waypoints Distance agrees with an independent
// all-pairs shortest-path computation (ErrNoRoute exactly when unreachable); a route starts at `from`, ends at
// `to`, walks only existing edges, its length is the sum of the edges it walks, and it is flagged estimated
// exactly when one of those edges is.
func TestDistanceIsTheShortestRouteProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		z := propDrawZone(t, false)
		index, want := propAllPairs(z.graph)
		nodes := z.graph.AllNodes()
		from, to := rapid.SampledFrom(nodes).Draw(t, "from"), rapid.SampledFrom(nodes).Draw(t, "to")
		route, err := z.graph.Distance(from, to)
		w := want[index[from]][index[to]]
		if math.IsInf(w, 1) {
			if !errors.Is(err, travel.ErrNoRoute) {
				t.Fatalf("Distance(%v,%v) = %v, %v; want ErrNoRoute", from, to, route, err)
			}
			return
		}
		if err != nil {
			t.Fatalf("Distance(%v,%v): %v, oracle says %v metres", from, to, err, w)
		}
		if math.Abs(route.MetresM-w) > propEps*(1+w) {
			t.Fatalf("Distance(%v,%v) = %v, oracle says %v", from, to, route.MetresM, w)
		}
		propCheckRoute(t, z.graph, route, from, to)
	})
}

// TestDistanceMetricProp: on a zone whose aisles are all two-way, every distance is symmetric, zero only from a
// waypoint to itself (a one-node route), and obeys the triangle inequality; an unknown waypoint is refused.
func TestDistanceMetricProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		z := propDrawZone(t, true)
		nodes := z.graph.AllNodes()
		a, b, c := rapid.SampledFrom(nodes).Draw(t, "a"), rapid.SampledFrom(nodes).Draw(t, "b"), rapid.SampledFrom(nodes).Draw(t, "c")

		self, err := z.graph.Distance(a, a)
		if err != nil || self.MetresM != 0 || self.Estimated || len(self.Nodes) != 1 || self.Nodes[0] != a {
			t.Fatalf("Distance(a,a) = %+v, %v", self, err)
		}
		propCheckSymmetry(t, z.graph, a, b)
		propCheckTriangle(t, z.graph, a, b, c)
		ghost := travel.Node{AisleID: "NOPE", Bay: "99"}
		if _, err := z.graph.Distance(a, ghost); !errors.Is(err, travel.ErrUnknownNode) {
			t.Fatalf("Distance to an unknown waypoint: %v", err)
		}
		if _, err := z.graph.Distance(ghost, a); !errors.Is(err, travel.ErrUnknownNode) {
			t.Fatalf("Distance from an unknown waypoint: %v", err)
		}
	})
}

func propCheckSymmetry(t *rapid.T, g travel.Graph, a, b travel.Node) {
	ab, errAB := g.Distance(a, b)
	ba, errBA := g.Distance(b, a)
	if (errAB == nil) != (errBA == nil) {
		t.Fatalf("reachability is not symmetric on a two-way zone: %v vs %v", errAB, errBA)
	}
	if errAB != nil {
		return
	}
	if math.Abs(ab.MetresM-ba.MetresM) > propEps*(1+ab.MetresM) {
		t.Fatalf("d(a,b) = %v, d(b,a) = %v", ab.MetresM, ba.MetresM)
	}
	if a != b && ab.MetresM <= 0 {
		t.Fatalf("distinct waypoints %v and %v are %v apart", a, b, ab.MetresM)
	}
}

func propCheckTriangle(t *rapid.T, g travel.Graph, a, b, c travel.Node) {
	ab, errAB := g.Distance(a, b)
	bc, errBC := g.Distance(b, c)
	if errAB != nil || errBC != nil {
		return
	}
	ac, errAC := g.Distance(a, c)
	if errAC != nil {
		t.Fatalf("a reaches b and b reaches c, but a cannot reach c: %v", errAC)
	}
	if ac.MetresM > ab.MetresM+bc.MetresM+propEps*(1+ac.MetresM) {
		t.Fatalf("triangle inequality: d(a,c) %v > d(a,b) %v + d(b,c) %v", ac.MetresM, ab.MetresM, bc.MetresM)
	}
}

// TestOneWayAisleOnlyGoesForwardProp: on a single one-way aisle, walking forward along the bay order is
// reachable and walking back is not; the forward length is the centreline (or pitch times the gaps).
func TestOneWayAisleOnlyGoesForwardProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		bays := rapid.SliceOfNDistinct(rapid.SampledFrom([]string{"01", "02", "03", "04", "05", "06"}), 2, 6, func(s string) string { return s }).Draw(t, "bays")
		pitch := rapid.Float64Range(0.1, 5).Draw(t, "pitch")
		centreline := 0.0
		if rapid.Bool().Draw(t, "hasCentreline") {
			centreline = rapid.Float64Range(0.5, 60).Draw(t, "centreline")
		}
		g := travel.Build([]travel.AisleGeom{{AisleID: "A", Bays: bays, OneWay: true, CentrelineM: centreline}}, nil, travel.Pitch{BayPitchM: pitch, LevelPitchM: 1})
		i := rapid.IntRange(0, len(bays)-2).Draw(t, "i")
		j := rapid.IntRange(i+1, len(bays)-1).Draw(t, "j")
		first, later := travel.Node{AisleID: "A", Bay: bays[i]}, travel.Node{AisleID: "A", Bay: bays[j]}
		route, err := g.Distance(first, later)
		if err != nil {
			t.Fatalf("forward walk refused: %v", err)
		}
		per := pitch
		if centreline > 0 {
			per = centreline / float64(len(bays)-1)
		}
		if want := per * float64(j-i); math.Abs(route.MetresM-want) > propEps*(1+want) || route.Estimated != (centreline == 0) {
			t.Fatalf("forward %d gaps = %v (estimated %v), want %v (estimated %v)", j-i, route.MetresM, route.Estimated, want, centreline == 0)
		}
		if _, err := g.Distance(later, first); !errors.Is(err, travel.ErrNoRoute) {
			t.Fatalf("walking against a one-way aisle: %v", err)
		}
	})
}
