package opendata

import (
	"math"
	"slices"
)

// stalls reads a list of single spaces drawn as areas (GeoJSON geometries in a
// JSON array), and puts together those of one type that are side by side:
// a row of 12 motorcycle spaces is one parking. Those with less than least
// spaces are left out.
func stalls(column string, gap float64, least int, values ...string) func([]byte) ([]Place, error) {
	return func(b []byte) ([]Place, error) {
		var rows []struct {
			Geom *geometry `json:"the_geom"`
		}
		var kinds []row
		if err := decode(b, &rows); err != nil {
			return nil, err
		}
		if err := decode(b, &kinds); err != nil {
			return nil, err
		}
		var shapes [][][2]float64
		for i, r := range rows {
			if v := r.Geom.vertices(); slices.Contains(values, kinds[i].str(column)) && len(v) > 0 {
				shapes = append(shapes, v)
			}
		}
		var out []Place
		for _, group := range groups(shapes, gap) {
			if len(group) < least {
				continue
			}
			var x, y float64
			for _, i := range group {
				cx, cy := centre(shapes[i])
				x, y = x+cx, y+cy
			}
			n := float64(len(group))
			out = append(out, Place{X: x / n, Y: y / n, Capacity: len(group)})
		}
		return out, nil
	}
}

// groups joins the shapes with two vertices closer than gap metres (degrees are
// made metres at the latitude of each shape: enough over a few metres).
func groups(shapes [][][2]float64, gap float64) [][]int {
	parent := make([]int, len(shapes))
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	type vertex struct {
		x, y  float64
		shape int
	}
	const metres = 111_320
	cells := map[[2]int][]vertex{}
	for i, s := range shapes {
		for _, p := range s {
			v := vertex{p[0] * metres * math.Cos(p[1]*math.Pi/180), p[1] * metres, i}
			cx, cy := int(math.Floor(v.x/gap)), int(math.Floor(v.y/gap))
			for dx := -1; dx <= 1; dx++ {
				for dy := -1; dy <= 1; dy++ {
					for _, o := range cells[[2]int{cx + dx, cy + dy}] {
						if o.shape != i && math.Hypot(o.x-v.x, o.y-v.y) <= gap {
							parent[find(i)] = find(o.shape)
						}
					}
				}
			}
			cells[[2]int{cx, cy}] = append(cells[[2]int{cx, cy}], v)
		}
	}
	index := map[int]int{}
	var out [][]int
	for i := range shapes {
		root := find(i)
		k, ok := index[root]
		if !ok {
			k = len(out)
			index[root] = k
			out = append(out, nil)
		}
		out[k] = append(out[k], i)
	}
	return out
}
