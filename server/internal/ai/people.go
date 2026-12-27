package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// SchemaPersonV1 is person.json's schema (sidecar-schema §8).
const SchemaPersonV1 = "qmember/person/v1"

// PeopleDir holds one directory per named person.
const PeopleDir = "people"

const personFile = "person.json"

// sameFace is how much two boxes in one picture must overlap to be the same
// face, also when another detector drew the second one.
const sameFace = 0.4

// PersonFace is a face somebody said is this person: a place in a picture,
// not a model's numbers, so a name outlives every model.
type PersonFace struct {
	MemoryID string `json:"memory_id"`
	Box      Box    `json:"box"`
	By       string `json:"by"`
	At       string `json:"at"`
}

// Person is people/<ULID>/person.json: what somebody wrote or decided, so it
// is a file and not a database row (ADR 0026 §5).
type Person struct {
	Schema    string       `json:"schema"`
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	CreatedAt string       `json:"created_at"`
	Faces     []PersonFace `json:"faces"`
}

// Has reports whether somebody said that this face is the person.
func (p *Person) Has(memoryID string, box Box) bool {
	for _, f := range p.Faces {
		if f.MemoryID == memoryID && Overlap(f.Box, box) >= sameFace {
			return true
		}
	}
	return false
}

// ReadPeople reads every person, ordered by ID. A file that can't be read is
// reported and left alone; the others are still returned.
func ReadPeople(r *dataroot.Root) ([]*Person, error) {
	es, err := os.ReadDir(r.Abs(PeopleDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Person
	var problems []error
	for _, e := range es {
		if !e.IsDir() || !ulid.Valid(e.Name()) {
			continue
		}
		b, err := os.ReadFile(r.Abs(PeopleDir + "/" + e.Name() + "/" + personFile))
		if errors.Is(err, fs.ErrNotExist) {
			continue // created and never filled, or taken back
		}
		var p Person
		if err == nil {
			err = json.Unmarshal(b, &p)
		}
		if err == nil && (p.Schema != SchemaPersonV1 || p.ID != e.Name() || p.Name == "") {
			err = errors.New("not a person.json of this version")
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("people/%s: %w", e.Name(), err))
			continue
		}
		out = append(out, &p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, errors.Join(problems...)
}

// WritePerson writes person.json atomically.
func WritePerson(r *dataroot.Root, p *Person) error {
	dir := r.Abs(PeopleDir + "/" + p.ID)
	if err := dataroot.MkdirAllSynced(dir); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(p); err != nil {
		return err
	}
	return dataroot.WriteFileAtomic(dir+"/"+personFile, buf.Bytes())
}

// RemovePerson takes a name back.
func RemovePerson(r *dataroot.Root, id string) error {
	if !ulid.Valid(id) {
		return fs.ErrNotExist
	}
	dir := r.Abs(PeopleDir + "/" + id)
	if err := os.Remove(dir + "/" + personFile); err != nil {
		return err
	}
	return dataroot.SyncDir(dir)
}
