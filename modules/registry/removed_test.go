package registry_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// heldBody is a body whose bytes wait until the test lets them go. reading is closed when the server first asks for them.
type heldBody struct {
	reading, release chan struct{}
	asked            bool
	rest             io.Reader
}

func (b *heldBody) Read(p []byte) (int, error) {
	if !b.asked {
		b.asked = true
		close(b.reading)
		<-b.release
	}
	return b.rest.Read(p)
}

// held sends a request whose body is held back, runs meanwhile once the server reads it, and then lets it go.
func (w *world) held(meanwhile func(), token, method, path, body string, header ...string) *httptest.ResponseRecorder {
	w.t.Helper()
	b := &heldBody{reading: make(chan struct{}), release: make(chan struct{}), rest: strings.NewReader(body)}
	answered := make(chan *httptest.ResponseRecorder, 1)
	go func() { answered <- w.send(token, method, path, b, header...) }()
	select {
	case <-b.reading:
	case res := <-answered:
		w.t.Fatalf("answered before the body was read: %d %q", res.Code, res.Body.String())
	}
	meanwhile()
	close(b.release)
	return <-answered
}

// Someone removed while their upload is under way does not finish it: nothing becomes lasting.
func TestOneRemovedWhileUploadingMakesNothingLasting(t *testing.T) {
	layer := "a layer sent slowly"
	for name, send := range map[string]func(w *world) *httptest.ResponseRecorder{
		"the end of an upload": func(w *world) *httptest.ResponseRecorder {
			at := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start").Header().Get("Location")
			return w.held(func() { w.remove("developer") }, "developer", http.MethodPut, at+"?digest="+digestOf(layer), layer)
		},
		"an upload in one request": func(w *world) *httptest.ResponseRecorder {
			return w.held(func() { w.remove("developer") }, "developer", http.MethodPost, "/v2/acme/app/blobs/uploads/?digest="+digestOf(layer), layer)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			res := send(w)
			if res.Code != http.StatusForbidden || code(res) != "DENIED" {
				t.Errorf("%d %q", res.Code, res.Body.String())
			}
			w.want(http.StatusNotFound, w.ask("owner", http.MethodHead, "/v2/acme/app/blobs/"+digestOf(layer), ""), "the blob")
		})
	}
	t.Run("a manifest push that would move a tag", func(t *testing.T) {
		w := newWorld(t)
		old := w.pushImage("developer", "acme/app", "latest", `{}`, "one")
		w.pushBlob("developer", "acme/app", "two")
		m := image(`{}`, "two")
		res := w.held(func() { w.remove("developer") }, "developer", http.MethodPut, "/v2/acme/app/manifests/latest", m, "Content-Type", manifestType)
		if res.Code != http.StatusForbidden {
			t.Errorf("%d %q", res.Code, res.Body.String())
		}
		if got := w.ask("owner", http.MethodGet, "/v2/acme/app/manifests/latest", ""); got.Body.String() != old {
			t.Errorf("latest is now %q", got.Body.String())
		}
		w.want(http.StatusNotFound, w.ask("owner", http.MethodGet, "/v2/acme/app/manifests/"+digestOf(m), ""), "the manifest")
		if pushed, moved := w.facts("registry.manifest_pushed"), w.facts("registry.tag_moved"); len(pushed) != 1 || len(moved) != 1 {
			t.Errorf("recorded: %d pushes, %d moves", len(pushed), len(moved))
		}
	})
	// A delete and a mount have no body to hold: here the caller goes right after the door has let them in.
	t.Run("a delete and a mount", func(t *testing.T) {
		w := newWorld(t)
		m := w.pushImage("owner", "acme/app", "latest", `{}`, "one")
		asked := func(method, path string) {
			t.Helper()
			w.removed.Delete(callers["owner"].id)
			w.removeOnceAsked("owner")
			w.want(http.StatusForbidden, w.ask("owner", method, path, ""), method+" "+path)
		}
		for _, path := range []string{"/v2/acme/app/manifests/latest", "/v2/acme/app/manifests/" + digestOf(m)} {
			asked(http.MethodDelete, path)
		}
		asked(http.MethodPost, "/v2/acme/other/blobs/uploads/?mount="+digestOf("one")+"&from=acme/app")
		w.want(http.StatusOK, w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/latest", ""), "the manifest is there")
		w.want(http.StatusNotFound, w.ask("viewer", http.MethodHead, "/v2/acme/other/blobs/"+digestOf("one"), ""), "nothing was mounted")
	})
}
