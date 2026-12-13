package admin

import (
	"context"
	"net/http"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
)

// MemberObject is a member as the API shows it (api.md §3.8).
type MemberObject struct {
	Handle      string `json:"handle"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
}

func memberObject(m auth.Member) MemberObject {
	return MemberObject{Handle: m.Handle, DisplayName: m.DisplayName, Role: m.Role}
}

// MeResponse is the body of GET /api/v1/me.
type MeResponse struct {
	Member MemberObject `json:"member"`
	Device PairDevice   `json:"device"`
}

// MembersResponse is the body of GET /api/v1/members.
type MembersResponse struct {
	Members []MemberObject `json:"members"`
}

func (s *server) routeMembers() {
	s.handleDevice("GET /api/v1/me", s.me)
	s.mux.HandleFunc("/api/v1/me", methodNotAllowed("GET, HEAD"))
	s.handleDevice("GET /api/v1/members", s.members)
	s.mux.HandleFunc("/api/v1/members", methodNotAllowed("GET, HEAD"))
}

// me serves GET /api/v1/me (api.md §3.8): the caller's member and device.
func (s *server) me(w http.ResponseWriter, r *http.Request) {
	dev, _ := DeviceFrom(r.Context())
	mem, _ := MemberFrom(r.Context())
	writeJSON(w, http.StatusOK, MeResponse{Member: memberObject(mem), Device: pairDevice(dev, s.now())})
}

// members serves GET /api/v1/members (api.md §3.8): the active members, in
// the order they were created.
func (s *server) members(w http.ResponseWriter, r *http.Request) {
	ms, err := s.auth.Members(r.Context())
	if err != nil {
		s.log.Error("listing members failed", "err", err)
		internalError(w)
		return
	}
	out := MembersResponse{Members: []MemberObject{}}
	for _, m := range ms {
		if !m.Revoked() {
			out.Members = append(out.Members, memberObject(m))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// view is what one caller may see (api.md §3.9): the owner sees everything;
// a member sees their own uploads and the albums they own or that are
// shared with them, with the memories in them.
type view struct {
	mem    auth.Member
	groups map[string]*sidecar.Group // every group, by id
}

func (s *server) viewFor(ctx context.Context, mem auth.Member) (*view, error) {
	gs, err := s.opts.Index.Groups(ctx)
	if err != nil {
		return nil, err
	}
	v := &view{mem: mem, groups: make(map[string]*sidecar.Group, len(gs))}
	for _, g := range gs {
		v.groups[g.ID] = g
	}
	return v, nil
}

// albumVisible: the archive's owner, the album's owner, or shared with.
func (v *view) albumVisible(g *sidecar.Group) bool {
	return v.mem.IsOwner() || g.OwnerHandle() == v.mem.Handle || g.SharedWithHandle(v.mem.Handle)
}

// albumEditable: the album's owner or the archive's owner (api.md §3.10).
func (v *view) albumEditable(g *sidecar.Group) bool {
	return v.mem.IsOwner() || g.OwnerHandle() == v.mem.Handle
}

// memoryVisible: the owner; an uploader; or in an album the caller sees.
func (v *view) memoryVisible(m *sidecar.Memory) bool {
	if v.mem.IsOwner() || m.UploadedByHandle(v.mem.Handle) {
		return true
	}
	for _, id := range m.Groups {
		if g := v.groups[id]; g != nil && v.albumVisible(g) {
			return true
		}
	}
	return false
}

// object is the memory object for this caller: groups lists only the
// albums they can see (api.md §3.6).
func (v *view) object(m *sidecar.Memory) MemoryObject {
	o := memoryObject(m)
	groups := make([]string, 0, len(m.Groups))
	for _, id := range m.Groups {
		if g := v.groups[id]; g != nil && v.albumVisible(g) {
			groups = append(groups, id)
		}
	}
	o.Groups = groups
	return o
}
