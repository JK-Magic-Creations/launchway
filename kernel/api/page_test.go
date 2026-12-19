package api_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type page struct {
	Items []struct {
		Name string `json:"name"`
	} `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func (w *world) page(path string) (page, reply) {
	w.t.Helper()
	r := w.do("GET", path, "bob", "")
	var p page
	if r.status == 200 {
		if err := json.Unmarshal(r.body, &p); err != nil {
			w.t.Fatal(err)
		}
	}
	return p, r
}

func names(p page) string {
	var out []string
	for _, i := range p.Items {
		out = append(out, i.Name)
	}
	return strings.Join(out, ",")
}

func TestAListIsReadPageByPageWithNoRowSkippedOrRepeated(t *testing.T) {
	w := newWorld(t, options{})
	var seen []string
	path := thingsPath + "?limit=2"
	for range 5 {
		p, r := w.page(path)
		if r.status != 200 {
			t.Fatalf("%s: %d %s", path, r.status, r.body)
		}
		seen = append(seen, names(p))
		if p.NextCursor == nil {
			break
		}
		path = thingsPath + "?limit=2&cursor=" + *p.NextCursor
	}
	if got := strings.Join(seen, "|"); got != "alpha,bravo|charlie,delta|echo" {
		t.Errorf("the pages: %s", got)
	}
}

func TestASortAndAFilterAreHonouredAndBoundIntoTheCursor(t *testing.T) {
	w := newWorld(t, options{})
	p, _ := w.page(thingsPath + "?sort=created&limit=2")
	if names(p) != "echo,delta" || p.NextCursor == nil {
		t.Fatalf("sorted: %s", names(p))
	}
	if q, r := w.page(thingsPath + "?limit=2&state=open"); r.status != 200 || names(q) != "alpha,charlie" {
		t.Errorf("filtered: %d %s", r.status, names(q))
	}
	if _, r := w.page(thingsPath + "?sort=name&limit=2&cursor=" + *p.NextCursor); r.status != 400 || r.code(t) != "invalid_cursor" {
		t.Errorf("a cursor on another sort: %d %s", r.status, r.body)
	}
	if _, r := w.page(thingsPath + "?sort=created&limit=2&state=open&cursor=" + *p.NextCursor); r.code(t) != "invalid_cursor" {
		t.Errorf("a cursor under another filter: %d %s", r.status, r.body)
	}
	if _, r := w.page("/v1/organizations/globex/things?sort=created&limit=2&cursor=" + *p.NextCursor); r.code(t) != "invalid_cursor" {
		t.Errorf("a cursor in another Organization: %d %s", r.status, r.body)
	}
	if _, r := w.page(thingsPath + "?sort=created&limit=2&cursor=" + *p.NextCursor); r.status != 200 {
		t.Errorf("the cursor in its own place: %d", r.status)
	}
}

func TestACursorIsBoundToThePathItWasMadeFor(t *testing.T) {
	w := newWorld(t, options{})
	const one = thingsPath + "/0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10/parts"
	const other = thingsPath + "/0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b11/parts"
	p, r := w.page(one + "?limit=2")
	if r.status != 200 || p.NextCursor == nil {
		t.Fatalf("first page: %d %s", r.status, r.body)
	}
	if _, bad := w.page(other + "?limit=2&cursor=" + *p.NextCursor); bad.status != 400 || bad.code(t) != "invalid_cursor" {
		t.Errorf("a cursor on another path of the same operation: %d %s", bad.status, bad.body)
	}
	if _, bad := w.page(thingsPath + "?limit=2&cursor=" + *p.NextCursor); bad.code(t) != "invalid_cursor" {
		t.Errorf("a cursor on another operation: %d %s", bad.status, bad.body)
	}
	q, r := w.page(one + "?limit=2&cursor=" + *p.NextCursor)
	if r.status != 200 || names(q) != "charlie,delta" {
		t.Errorf("the cursor on its own path: %d %s", r.status, r.body)
	}
	payload, sig, _ := strings.Cut(*p.NextCursor, ".")
	if _, bad := w.page(one + "?limit=2&cursor=" + payload + "x." + sig); bad.code(t) != "invalid_cursor" {
		t.Errorf("a tampered cursor: %d %s", bad.status, bad.body)
	}
}

func TestATamperedOrExpiredCursorIsRefused(t *testing.T) {
	w := newWorld(t, options{})
	p, _ := w.page(thingsPath + "?limit=2")
	good := *p.NextCursor
	payload, sig, _ := strings.Cut(good, ".")
	flip := func(s string) string {
		b := []byte(s)
		if b[0] == 'A' {
			b[0] = 'B'
		} else {
			b[0] = 'A'
		}
		return string(b)
	}
	for name, bad := range map[string]string{"a changed payload": flip(payload) + "." + sig, "a changed signature": payload + "." + flip(sig), "no signature": payload, "garbage": "!!!.???", "empty parts": "."} {
		if _, r := w.page(thingsPath + "?limit=2&cursor=" + bad); r.status != 400 || r.code(t) != "invalid_cursor" {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	w.clk.Advance(25 * time.Hour)
	if _, r := w.page(thingsPath + "?limit=2&cursor=" + good); r.status != 400 || r.code(t) != "invalid_cursor" {
		t.Errorf("an expired cursor: %d %s", r.status, r.body)
	}
}

func TestThePageSizeAndTheSortAreBoundedByTheContract(t *testing.T) {
	w := newWorld(t, options{})
	for _, q := range []string{"limit=0", "limit=6", "limit=-1", "limit=x", "limit=2&limit=3", "sort=password", "state=gone", "unknown=1", "cursor=" + strings.Repeat("a", 1025)} {
		if _, r := w.page(thingsPath + "?" + q); r.status != 400 || r.code(t) != "invalid_request" {
			t.Errorf("?%.30s: %d %s", q, r.status, r.body)
		}
	}
}
