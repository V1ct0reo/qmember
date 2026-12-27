package ai

import (
	"runtime"
	"sort"
	"sync"
)

// Face is a stored face.
type Face struct {
	ID       string
	MemoryID string
	Box      Box
	Score    float64
	Vector   []float32
}

// Group is a set of faces that look like one person.
type Group struct {
	// Person is the ID of the person somebody named, or "".
	Person string
	// Faces are indexes into the grouped faces, the most typical first.
	Faces []int
}

func dot(a, b []float32) float32 {
	if len(a) != len(b) {
		return -1
	}
	var s0, s1, s2, s3 float32
	i := 0
	for ; i+4 <= len(a); i += 4 {
		s0 += a[i] * b[i]
		s1 += a[i+1] * b[i+1]
		s2 += a[i+2] * b[i+2]
		s3 += a[i+3] * b[i+3]
	}
	for ; i < len(a); i++ {
		s0 += a[i] * b[i]
	}
	return s0 + s1 + s2 + s3
}

// GroupFaces puts faces into groups of the same person, the largest first:
// density-based (DBSCAN), as Immich does it. A face with at least minFaces
// faces (itself included) within maxDistance is a core of a group; cores
// within reach of each other are one group, and any other face joins the
// nearest core in reach. What is left belongs to nobody.
//
// named says whom somebody has already named (face index to person). A
// group with one named person is that person. In a group with several, each
// face goes to the nearest named one, so a name given once keeps two
// look-alikes apart. The distance is 1 - cosine.
func GroupFaces(faces []Face, named map[int]string, maxDistance float64, minFaces int) []Group {
	n := len(faces)
	reach := float32(1 - maxDistance)
	near := make([][]int32, n)
	// The whole table of pairs, one row at a time on every processor.
	var wg sync.WaitGroup
	rows := make(chan int)
	for range min(runtime.GOMAXPROCS(0), max(n, 1)) {
		wg.Go(func() {
			for i := range rows {
				for j := range faces {
					if i != j && dot(faces[i].Vector, faces[j].Vector) >= reach {
						near[i] = append(near[i], int32(j))
					}
				}
			}
		})
	}
	for i := range n {
		rows <- i
	}
	close(rows)
	wg.Wait()

	core := func(i int) bool { return len(near[i])+1 >= minFaces }
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var root func(int) int
	root = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	for i := range n {
		if core(i) {
			for _, j := range near[i] {
				if core(int(j)) {
					parent[root(i)] = root(int(j))
				}
			}
		}
	}
	nearest := func(i int, ok func(int) bool) (int, bool) {
		best, bestDot := -1, reach
		for _, j := range near[i] {
			if d := dot(faces[i].Vector, faces[j].Vector); ok(int(j)) && d >= bestDot {
				best, bestDot = int(j), d
			}
		}
		return best, best >= 0
	}
	isNamed := func(i int) bool { return named[i] != "" }
	clusters := map[int][]int{}
	people := map[string][]int{}
	for i := range n {
		switch {
		case core(i):
			clusters[root(i)] = append(clusters[root(i)], i)
		case isNamed(i):
			people[named[i]] = append(people[named[i]], i)
		default:
			if j, ok := nearest(i, core); ok {
				clusters[root(j)] = append(clusters[root(j)], i)
			} else if j, ok := nearest(i, isNamed); ok {
				people[named[j]] = append(people[named[j]], i)
			}
		}
	}

	var out []Group
	for _, c := range clusters {
		var anchors []int
		who := map[string]bool{}
		for _, i := range c {
			if isNamed(i) {
				anchors = append(anchors, i)
				who[named[i]] = true
			}
		}
		if len(anchors) == 0 {
			out = append(out, Group{Faces: c})
			continue
		}
		for _, i := range c {
			p := named[i]
			if p == "" && len(who) == 1 {
				p = named[anchors[0]]
			}
			if p == "" {
				best := float32(-2)
				for _, a := range anchors {
					if d := dot(faces[i].Vector, faces[a].Vector); d > best {
						best, p = d, named[a]
					}
				}
			}
			people[p] = append(people[p], i)
		}
	}
	for p, c := range people {
		out = append(out, Group{Person: p, Faces: c})
	}
	for _, g := range out {
		sortTypical(faces, g.Faces)
	}
	sort.Slice(out, func(a, b int) bool {
		if len(out[a].Faces) != len(out[b].Faces) {
			return len(out[a].Faces) > len(out[b].Faces)
		}
		return faces[out[a].Faces[0]].ID < faces[out[b].Faces[0]].ID
	})
	return out
}

// sortTypical orders a group's faces by how close they are to its middle.
func sortTypical(faces []Face, group []int) {
	mid := make([]float32, len(faces[group[0]].Vector))
	for _, i := range group {
		for k, x := range faces[i].Vector {
			if k < len(mid) {
				mid[k] += x
			}
		}
	}
	d := make(map[int]float32, len(group))
	for _, i := range group {
		d[i] = dot(faces[i].Vector, mid)
	}
	sort.Slice(group, func(a, b int) bool {
		if d[group[a]] != d[group[b]] {
			return d[group[a]] > d[group[b]]
		}
		return faces[group[a]].ID < faces[group[b]].ID
	})
}

// Conflicts counts the faces that share a group with another face of the
// same picture. One person is in a picture once (mirrors and collages
// aside), so these are mistakes, and they can be counted without anybody
// checking: it compares models and distances on a family's own photos.
func Conflicts(faces []Face, groups []Group) int {
	n := 0
	for _, g := range groups {
		in := map[string]int{}
		for _, i := range g.Faces {
			in[faces[i].MemoryID]++
		}
		for _, c := range in {
			if c > 1 {
				n += c
			}
		}
	}
	return n
}

// Overlap is the shared area of two boxes over their joint area.
func Overlap(a, b Box) float64 {
	w := min(a[0]+a[2], b[0]+b[2]) - max(a[0], b[0])
	h := min(a[1]+a[3], b[1]+b[3]) - max(a[1], b[1])
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h / (a[2]*a[3] + b[2]*b[3] - w*h)
}
