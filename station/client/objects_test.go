package client_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Each call on an object is the route of the contract, signed as the server verifies, with the fence in the query or the body, and a part
// carries its SHA-256 in the header the server checks as the bytes arrive; the answers are read as the contract gives them.
func TestTheCallsOnAnObjectAreTheRoutesOfTheContract(t *testing.T) {
	item := uuid.New()
	answers := map[string]string{
		"/parts":   `{"received":7}`,
		"/start":   `{"part_size":8,"parts":3}`,
		"/parts/2": `{}`,
		"/commit":  `{"size":20}`,
	}
	var tail string
	s := newStation(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, answers[tail]) })
	base := "/v1/organizations/acme/station-items/" + item.String() + "/objects/log"
	check := func(wantTail, wantQuery, wantBody string) {
		t.Helper()
		got := s.handler.last(t)
		if got.method != http.MethodPut || got.path != base+wantTail || got.rawQuery != wantQuery || got.body != wantBody {
			t.Errorf("the request was %+v, want %s %s?%s %q", got, base+wantTail, wantTail, wantQuery, wantBody)
		}
		s.verify(t, got)
	}
	data := []byte("abcdefg")

	tail = "/parts"
	if n, err := s.client.AppendObject(t.Context(), item, "log", 4, 0, data); err != nil || n != 7 {
		t.Fatalf("a part appended: %d %v", n, err)
	}
	check("/parts", url.Values{"fence": {"4"}, "offset": {"0"}}.Encode(), string(data))

	tail = "/start"
	if size, parts, err := s.client.StartObject(t.Context(), item, "log", 4, 20); err != nil || size != 8 || parts != 3 {
		t.Fatalf("a start: %d %d %v", size, parts, err)
	}
	check("/start", "", `{"fence":4,"size":20}`)

	tail = "/parts/2"
	if err := s.client.UploadObjectPart(t.Context(), item, "log", 4, 2, data); err != nil {
		t.Fatal(err)
	}
	check("/parts/2", "fence=4", string(data))

	tail = "/commit"
	if size, err := s.client.CommitObject(t.Context(), item, "log", 4, 20, ""); err != nil || size != 20 {
		t.Fatalf("a commit: %d %v", size, err)
	}
	check("/commit", "", `{"fence":4,"size":20}`)
	if _, err := s.client.CommitObject(t.Context(), item, "log", 4, 20, "ab"); err != nil {
		t.Fatal(err)
	}
	check("/commit", "", `{"fence":4,"sha256":"ab","size":20}`)
}

// An answer that is not what the contract gives is an error of the call, not a zero.
func TestAnAnswerOfAnObjectCallThatIsNotJSONIsAnError(t *testing.T) {
	item := uuid.New()
	s := newStation(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, `not json`) })
	if _, err := s.client.AppendObject(t.Context(), item, "log", 1, 0, []byte("x")); err == nil {
		t.Error("an answer of a part that is not JSON was taken")
	}
	if _, _, err := s.client.StartObject(t.Context(), item, "log", 1, 1); err == nil {
		t.Error("an answer of a start that is not JSON was taken")
	}
	if _, err := s.client.CommitObject(t.Context(), item, "log", 1, 1, ""); err == nil {
		t.Error("an answer of a commit that is not JSON was taken")
	}
}

// A part of a file a module's route gives is asked for with the fence in the query and the bytes in Range, signed as the server verifies, and
// may be larger than an ordinary answer. A path or a length that is not one a Station may ask for is never sent.
func TestAPartOfAModulesFileIsAskedForByRange(t *testing.T) {
	want := strings.Repeat("x", 3<<20)
	s := newStation(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=5-3145732" {
			t.Errorf("the range is %q", r.Header.Get("Range"))
		}
		w.WriteHeader(http.StatusPartialContent)
		reply(t, w, want)
	})
	got, err := s.client.ModulePart(t.Context(), "/flight-work/one/inputs/two", 4, 5, 3<<20)
	if err != nil || string(got) != want {
		t.Fatalf("a part of %d bytes: %d, %v", len(want), len(got), err)
	}
	asked := s.handler.last(t)
	if asked.method != http.MethodGet || asked.path != "/v1/organizations/acme/flight-work/one/inputs/two" || asked.rawQuery != "fence=4" {
		t.Errorf("the request was %+v", asked)
	}
	s.verify(t, asked)
	for name, bad := range map[string]func() ([]byte, error){
		"a path out of the Organization": func() ([]byte, error) { return s.client.ModulePart(t.Context(), "/../other", 4, 0, 1) },
		"no length":                      func() ([]byte, error) { return s.client.ModulePart(t.Context(), "/a", 4, 0, 0) },
		"more than one answer holds":     func() ([]byte, error) { return s.client.ModulePart(t.Context(), "/a", 4, 0, 1<<30) },
	} {
		if _, err := bad(); err == nil {
			t.Errorf("%s was asked for", name)
		}
	}
}
