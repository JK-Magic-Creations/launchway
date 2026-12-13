package orgs_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// operator stands for the identity part: every request is an operator's session, signed in at authAt.
type operator struct {
	id     uuid.UUID
	clk    *clock.Fake
	authAt time.Time
}

func (o *operator) Authenticate(_ context.Context, _ *http.Request) (api.Principal, error) {
	return api.Principal{ID: o.id, Kind: entry.ActorOperator, Via: entry.ViaSession, TokenRef: o.id, AuthTime: o.authAt}, nil
}

// allowOperators allows an operator on a route outside every Organization that names a permission.
type allowOperators struct{}

func (allowOperators) Authorize(_ context.Context, req api.AuthzRequest) error {
	if req.Principal.Operator() && req.Organization.IsZero() && req.Permission != "" {
		return nil
	}
	return api.ErrDenied
}

type answer struct {
	status int
	body   []byte
}

func (a answer) code(t *testing.T) string {
	t.Helper()
	var p struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(a.body, &p); err != nil {
		t.Fatalf("%d %s: %v", a.status, a.body, err)
	}
	return p.Code
}

type served struct {
	*world
	srv http.Handler
	op  *operator
}

func newServed(t *testing.T) *served {
	t.Helper()
	w := newWorld(t)
	op := &operator{id: uuid.New(), clk: w.clk, authAt: w.clk.Now()}
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: []api.Module{w.svc}, Authenticator: op, Authorizer: allowOperators{},
		Organizations: api.CellOrganizations(w.cell), Platform: api.CellPlatform(w.cell), Recorder: w.rec, Crypt: w.keys, Clock: w.clk,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), DenialPacer: wait.NewFakePacer(), CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &served{world: w, srv: srv, op: op}
}

func (s *served) do(method, path string, body any) answer {
	s.t.Helper()
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			s.t.Fatal(err)
		}
		rd = bytes.NewReader(data)
	}
	r := httptest.NewRequestWithContext(s.t.Context(), method, path, rd)
	r.RemoteAddr = "192.0.2.1:40000"
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if method != "GET" {
		r.Header.Set("X-Launchway-CSRF", "1")
	}
	rec := httptest.NewRecorder()
	s.srv.ServeHTTP(rec, r)
	res := rec.Result()
	data, err := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); err != nil || cerr != nil {
		s.t.Fatal(errors.Join(err, cerr))
	}
	return answer{status: res.StatusCode, body: data}
}

func decode[T any](t *testing.T, a answer) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(a.body, &v); err != nil {
		t.Fatalf("%d %s: %v", a.status, a.body, err)
	}
	return v
}

// step is a request and the answer it must get: a status, and the problem's code when it is a refusal.
type step struct {
	name, method, path string
	body               any
	status             int
	code               string
	before             func()
}

func (s *served) run(steps []step) {
	s.t.Helper()
	for _, st := range steps {
		if st.before != nil {
			st.before()
		}
		r := s.do(st.method, st.path, st.body)
		if r.status != st.status || st.code != "" && r.code(s.t) != st.code {
			s.t.Errorf("%s: %d %s, want %d %s", st.name, r.status, r.body, st.status, st.code)
		}
	}
}

const base = "/v1/operator/organizations"

// create makes an Organization through the route and returns its path and its link.
func (s *served) create(slug string) (path, link string) {
	s.t.Helper()
	r := s.do("POST", base, map[string]string{"slug": slug, "name": slug, "key": "create-" + slug + "-1"})
	if r.status != 201 {
		s.t.Fatalf("create: %d %s", r.status, r.body)
	}
	c := decode[struct {
		Organization struct {
			ID uuid.UUID `json:"id"`
		} `json:"organization"`
		Invitation *struct {
			Link string `json:"link"`
		} `json:"invitation"`
	}](s.t, r)
	if c.Invitation == nil {
		s.t.Fatalf("a creation with no invitation: %s", r.body)
	}
	return base + "/" + c.Organization.ID.String(), c.Invitation.Link
}

// The operator's routes create, list and read Organizations; a slug taken by another key or one that cannot be used is refused,
// and so is a creation after the step-up has aged, which changes nothing.
func TestTheOperatorsRoutesCreateListAndReadOrganizations(t *testing.T) {
	s := newServed(t)
	path, link := s.create("acme")
	if !strings.HasPrefix(link, origin+"/join#lwi_") {
		t.Errorf("the link: %s", link)
	}
	s.create("beta")
	first := decode[struct {
		Items []struct {
			Slug string `json:"slug"`
		} `json:"items"`
		Next *uuid.UUID `json:"next"`
	}](t, s.do("GET", base+"?limit=1", nil))
	if len(first.Items) != 1 || first.Next == nil {
		t.Fatalf("the first page: %+v", first)
	}
	s.run([]step{
		{name: "the next page", method: "GET", path: base + "?limit=1&after=" + first.Next.String(), status: 200},
		{name: "a taken slug", method: "POST", path: base, body: map[string]string{"slug": "acme", "name": "Acme", "key": "create-acme-2"}, status: 409, code: "already_exists"},
		{name: "a slug that cannot be used", method: "POST", path: base, body: map[string]string{"slug": "Not A Slug", "name": "X", "key": "create-x-1"}, status: 400},
		{name: "an after that is not an id", method: "GET", path: base + "?after=nope", status: 400},
		{name: "get", method: "GET", path: path, status: 200},
		{name: "get one that does not exist", method: "GET", path: base + "/" + uuid.NewString(), status: 404},
		{name: "a creation without a recent step-up", method: "POST", path: base, body: map[string]string{"slug": "gamma", "name": "Gamma", "key": "create-gamma-1"},
			status: 401, code: "step_up_required", before: func() { s.op.authAt = s.clk.Now().Add(-10 * time.Minute) }},
	})
	if r := s.do("GET", base+"?state=active", nil); r.status != 200 || strings.Contains(string(r.body), "gamma") {
		t.Errorf("the list after a refused creation: %d %s", r.status, r.body)
	}
}

// The operator's routes suspend, resume, issue the invitation again and delete, and answer each refusal with the contract's
// problem: a reason off the list, a new invitation once there is a member, the status of a deletion not begun, a deletion whose
// slug does not match the path, and a deletion a participant refuses.
func TestTheOperatorsRoutesChangeTheStateOfAnOrganization(t *testing.T) {
	s := newServed(t)
	path, _ := s.create("acme")
	s.run([]step{
		{name: "a reason off the list", method: "POST", path: path + "/suspend", body: map[string]string{"reason": "because"}, status: 400},
		{name: "suspend", method: "POST", path: path + "/suspend", body: map[string]string{"reason": "billing"}, status: 200},
		{name: "resume", method: "POST", path: path + "/resume", body: map[string]string{"reason": "resolved"}, status: 200},
		{name: "a new invitation", method: "POST", path: path + "/invitation", body: map[string]any{}, status: 201},
		{name: "a new invitation with a member", method: "POST", path: path + "/invitation", body: map[string]any{}, status: 409, code: "has_members",
			before: func() { s.ids.member.Store(true) }},
		{name: "the Owners", method: "POST", path: path + "/owners", body: map[string]any{}, status: 200},
		{name: "the Owners of no Organization", method: "POST", path: "/v1/operator/organizations/" + uuid.NewString() + "/owners", body: map[string]any{}, status: 404},
		{name: "the status of a deletion not begun", method: "GET", path: path + "/deletion", status: 409, code: "conflict"},
		{name: "a deletion with another slug", method: "POST", path: path + "/deletion", body: map[string]string{"slug": "beta"}, status: 400},
		{name: "a refused deletion", method: "POST", path: path + "/deletion", body: map[string]string{"slug": "acme"}, status: 409, code: "deletion_refused",
			before: func() { s.holder.on.Store(true) }},
		{name: "a deletion", method: "POST", path: path + "/deletion", body: map[string]string{"slug": "acme"}, status: 202,
			before: func() { s.holder.on.Store(false) }},
	})
	if d := decode[struct {
		Done bool `json:"done"`
	}](t, s.do("GET", path+"/deletion", nil)); d.Done {
		t.Error("a deletion is done before the sweep")
	}
}
