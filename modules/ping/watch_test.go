package ping_test

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/modules/ping"
)

// user7 is the uuid of the caller of these tests.
const user7 = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"

type anyone struct{}

func (anyone) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	if text, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		if id, err := uuid.Parse(text); err == nil {
			return api.Principal{ID: id, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
		}
	}
	return api.Principal{}, api.ErrUnauthenticated
}

type everything struct{}

// permissions is the identity part's fragment as far as the contract needs it: the permission the Stations' routes name. The server's
// contract lints a route against the catalogue of every fragment it serves, the identity part's included. A module's test may not
// import the contract's package, so the fragment is the one a module that declares the permission makes.
type permissions struct{}

func (permissions) Manifest() module.Manifest {
	return module.Manifest{Name: "identitystub", Explain: "Stands for the identity part, which declares the Stations' permission.",
		Contract: []byte("x-launchway-permissions:\n  stations.work:\n    description: \"Lets a Station claim, renew, finish and hand back its items.\"\n    held: station\n")}
}

func (permissions) Start(context.Context, *module.Kit) error { return nil }

func (everything) Authorize(context.Context, api.AuthzRequest) error { return nil }

func TestTheWatchStreamSaysHelloThenTheTicksThatWereAskedFor(t *testing.T) {
	cell := wall.NewCell(t)
	wall.NewOrganization(t, cell, "acme")
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: moduletest.Start(t, ping.Module{}).API(), Identity: moduletest.Start(t, permissions{}).API()[0], Units: wall.Checker(t, cell), Organizations: api.CellOrganizations(cell), Authenticator: anyone{}, Authorizer: everything{},
		Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)}, Recorder: recordtest.Memory(), Crypt: crypttest.New(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()
	want := []string{`{"principal":"` + user7 + `","organization":"acme"}`, `{"n":1}`, `{"n":2}`}
	if got := events(t, ts, "?count=2", len(want)); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("events %v", got)
	}
	if got := events(t, ts, "", 4); len(got) != 4 || got[3] != `{"n":3}` {
		t.Errorf("with no count the default is three ticks: %v", got)
	}
}

// events opens the stream and reads n events.
func events(t *testing.T, ts *httptest.Server, query string, n int) []string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "GET", ts.URL+"/v1/organizations/acme/watch"+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+user7)
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			t.Log(cerr)
		}
	}()
	rd := bufio.NewReader(res.Body)
	var got []string
	for len(got) < n {
		line, rerr := rd.ReadString('\n')
		if rerr != nil {
			t.Fatalf("the stream ended after %v: %v", got, rerr)
		}
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			got = append(got, strings.TrimSpace(data))
		}
	}
	if res.Header.Get("Content-Type") != "text/event-stream" {
		t.Errorf("content type %q", res.Header.Get("Content-Type"))
	}
	return got
}
