package access_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
)

func codeOf(t *testing.T, r reply) (code string) {
	t.Helper()
	var p struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(r.body, &p); err != nil {
		t.Fatal(err)
	}
	return p.Code
}

// A Station whose clock is wrong is told so, and not that it is refused, once everything else about its request is right: with another key, for
// another request or once it is revoked it hears what everybody hears.
func TestAStationWhoseClockIsWrongIsToldSo(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, f.slug, f.pool.ID, nil, 5).Code)
	other := newStationKey(t)
	other.joined = st.joined
	const target = "/v1/organizations/acme/station-claims?wait=0"
	ask := func(by *station, off time.Duration, path string) string {
		t.Helper()
		token, err := stationkey.NewFor(by.key, st.joined.Organization, st.joined.Station, st.joined.KeyVersion,
			stationkey.Request{Method: "GET", Path: path, RawQuery: "wait=0"}, f.w.clk.Now().Add(off), time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		r := f.serve(f.signedWith(token, "GET", target, nil, ""))
		if r.status == 200 {
			return "taken"
		}
		if r.status != 401 {
			t.Fatalf("%d %s", r.status, r.body)
		}
		return codeOf(t, r)
	}
	path := "/v1/organizations/acme/station-claims"
	for name, c := range map[string]struct {
		by   *station
		off  time.Duration
		path string
		want string
	}{
		"right":                      {st, 0, path, "taken"},
		"an hour ahead":              {st, time.Hour, path, "clock_skew"},
		"an hour behind":             {st, -time.Hour, path, "clock_skew"},
		"another key, ahead":         {other, time.Hour, path, "unauthenticated"},
		"another request, ahead":     {st, time.Hour, path + "s", "unauthenticated"},
		"another key, at the time":   {other, 0, path, "unauthenticated"},
		"for a request of long ago ": {st, -24 * time.Hour, path, "clock_skew"},
	} {
		if got := ask(c.by, c.off, c.path); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	if r := f.s.do(f.owner, "DELETE", "/v1/organizations/acme/stations/"+st.joined.Station.String(), nil); r.status >= 300 {
		t.Fatalf("revoke: %d %s", r.status, r.body)
	}
	if got := ask(st, time.Hour, path); got != "unauthenticated" {
		t.Errorf("a revoked Station whose clock is wrong hears %s", got)
	}
}

// A claim names the run of the Station's program, and the word that earlier runs are over is held to it: it lets go of what they claimed and not
// of what this run claimed, unless it says that this one is over too.
func TestTheWordOfAStationIsHeldToTheRunOfItsProgram(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, f.slug, f.pool.ID, nil, 5).Code)
	claim := func(start string) int {
		t.Helper()
		f.enqueue(f.pool.ID)
		r := f.request(st, "GET", "/v1/organizations/acme/station-claims?wait=0", nil)
		r.Header.Set("Station-Start", start)
		return f.serve(r).status
	}
	drop := func(body map[string]any) access.StationDropped {
		t.Helper()
		r := f.as(st, "PUT", "/v1/organizations/acme/station-losses", body)
		var out access.StationDropped
		if err := json.Unmarshal(r.body, &out); r.status != 200 || err != nil {
			t.Fatalf("the word: %d %s", r.status, r.body)
		}
		return out
	}
	first, second := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	for _, start := range []uuid.UUID{first, second} {
		if status := claim(start.String()); status != 200 {
			t.Fatalf("the claim: %d", status)
		}
	}
	if got := claim("yesterday"); got < 400 || got >= 500 {
		t.Errorf("a run that is no id: %d, want a refusal", got)
	}
	for i, c := range []struct {
		body map[string]any
		want int64
	}{
		{map[string]any{"start": first}, 0},
		{map[string]any{"start": second}, 1},
		{map[string]any{"start": second}, 0},
		{map[string]any{"start": second, "is_start_over": true}, 1},
	} {
		if got := drop(c.body); got.Items != c.want {
			t.Errorf("word %d let go of %d items, want %d", i+1, got.Items, c.want)
		}
	}
	for name, body := range map[string]map[string]any{
		"an item and a run":         {"item": uuid.New(), "fence": 1, "start": first},
		"a run that is not named":   {"is_start_over": true},
		"an item without its fence": {"item": uuid.New()},
	} {
		if r := f.as(st, "PUT", "/v1/organizations/acme/station-losses", body); r.status != 422 {
			t.Errorf("%s: %d %s, want 422", name, r.status, r.body)
		}
	}
}
