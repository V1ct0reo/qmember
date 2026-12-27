package ai

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
)

// near returns a unit vector around centre c, spread by s.
func around(r *rand.Rand, c int, s float64) []float32 {
	v := make([]float32, 32)
	var n float64
	for i := range v {
		x := r.NormFloat64() * s
		if i == c {
			x++
		}
		v[i] = float32(x)
		n += x * x
	}
	for i := range v {
		v[i] /= float32(math.Sqrt(n))
	}
	return v
}

func people(r *rand.Rand, counts ...int) []Face {
	var out []Face
	for p, n := range counts {
		for i := range n {
			out = append(out, Face{ID: fmt.Sprintf("%d-%03d", p, i), MemoryID: fmt.Sprintf("m%d-%d", p, i), Vector: around(r, p, 0.05)})
		}
	}
	return out
}

func TestGroupFaces(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	faces := people(r, 12, 7, 2) // the third has too few faces for a group
	groups := GroupFaces(faces, nil, 0.4, 3)
	if len(groups) != 2 || len(groups[0].Faces) != 12 || len(groups[1].Faces) != 7 {
		t.Fatalf("groups = %+v", groups)
	}
	for _, g := range groups {
		for _, i := range g.Faces {
			if faces[i].ID[0] != faces[g.Faces[0]].ID[0] {
				t.Fatal("two people in one group")
			}
		}
	}
	if len(GroupFaces(faces, nil, 0.4, 2)) != 3 {
		t.Fatal("with two faces enough, the third person has a group")
	}
	if g := GroupFaces(nil, nil, 0.4, 3); len(g) != 0 {
		t.Fatalf("no faces = %+v", g)
	}
}

func TestGroupFacesNames(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	// One name is enough for the whole group.
	faces := people(r, 6, 6)
	groups := GroupFaces(faces, map[int]string{2: "elsa"}, 0.4, 3)
	if len(groups) != 2 {
		t.Fatalf("groups = %+v", groups)
	}
	for _, g := range groups {
		if want := map[byte]string{'0': "elsa", '1': ""}[faces[g.Faces[0]].ID[0]]; g.Person != want || len(g.Faces) != 6 {
			t.Fatalf("group = %+v, want %q", g, want)
		}
	}
	// So generous that both are one group: two names keep them apart.
	if g := GroupFaces(faces, nil, 1.2, 3); len(g) != 1 {
		t.Fatalf("not one group: %+v", g)
	}
	groups = GroupFaces(faces, map[int]string{0: "elsa", 7: "karl"}, 1.2, 3)
	if len(groups) != 2 || len(groups[0].Faces) != 6 || len(groups[1].Faces) != 6 {
		t.Fatalf("two names = %+v", groups)
	}
	// A named face that is like no other keeps its name.
	if g := GroupFaces(people(r, 1), map[int]string{0: "opa"}, 0.4, 3); len(g) != 1 || g[0].Person != "opa" {
		t.Fatalf("a single named face = %+v", g)
	}
}

func TestConflicts(t *testing.T) {
	faces := []Face{{MemoryID: "a"}, {MemoryID: "a"}, {MemoryID: "b"}, {MemoryID: "a"}}
	if n := Conflicts(faces, []Group{{Faces: []int{0, 1, 2}}, {Faces: []int{3}}}); n != 2 {
		t.Fatalf("conflicts = %d", n)
	}
}

func TestVector(t *testing.T) {
	v := []float32{0.5, -1, 0}
	got, err := decodeVector(encodeVector(v))
	if err != nil || len(got) != 3 || got[0] != 0.5 || got[1] != -1 {
		t.Fatalf("%v %v", got, err)
	}
	for _, b := range [][]byte{nil, {1, 2, 3}, encodeVector([]float32{float32(math.NaN())}), make([]byte, 4*(maxDim+1))} {
		if _, err := decodeVector(b); err == nil {
			t.Fatalf("%d bytes accepted", len(b))
		}
	}
}

func TestPersonFile(t *testing.T) {
	r, err := dataroot.Init(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ps, err := ReadPeople(r); err != nil || len(ps) != 0 {
		t.Fatalf("no people yet: %v %v", ps, err)
	}
	p := &Person{Schema: SchemaPersonV1, ID: "01M9NB4PXRV8N2QK4R7T1W9XAB", Name: "Tom & Käthe", Faces: []PersonFace{{MemoryID: "x", Box: Box{0.1, 0.1, 0.2, 0.2}, By: "owner"}}}
	if err := WritePerson(r, p); err != nil {
		t.Fatal(err)
	}
	ps, err := ReadPeople(r)
	if err != nil || len(ps) != 1 || ps[0].Name != p.Name {
		t.Fatalf("read back %v %v", ps, err)
	}
	if !ps[0].Has("x", Box{0.11, 0.1, 0.2, 0.21}) || ps[0].Has("x", Box{0.5, 0.5, 0.2, 0.2}) || ps[0].Has("y", p.Faces[0].Box) {
		t.Fatal("Has goes by the place in the picture")
	}
	if err := RemovePerson(r, "../media"); err == nil {
		t.Fatal("a path as an ID was accepted")
	}
	if err := RemovePerson(r, p.ID); err != nil {
		t.Fatal(err)
	}
	if ps, err = ReadPeople(r); err != nil || len(ps) != 0 {
		t.Fatalf("after removing: %v %v", ps, err)
	}
}
