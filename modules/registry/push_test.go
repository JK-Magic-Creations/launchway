package registry_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// An image is pushed in parts and whole, and pulled back byte for byte by its tag and by its digest.
func TestAnImageIsPushedAndPulled(t *testing.T) {
	w := newWorld(t)
	w.want(http.StatusOK, w.ask("viewer", http.MethodGet, "/v2/", ""), "the version check")
	if res := w.want(http.StatusUnauthorized, w.ask("", http.MethodGet, "/v2/", ""), "the version check with no credential"); !strings.HasPrefix(res.Header().Get("WWW-Authenticate"), "Basic ") {
		t.Errorf("the challenge: %q", res.Header().Get("WWW-Authenticate"))
	}
	layer := strings.Repeat("layer of bytes ", 4000)
	pushInParts(w, layer)
	config := `{"os":"linux"}`
	w.pushBlob("developer", "acme/team/app", config)
	m := image(config, layer)
	res := w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/team/app/manifests/v1", m, "Content-Type", manifestType), "push the manifest")
	if res.Header().Get("Docker-Content-Digest") != digestOf(m) {
		t.Errorf("the manifest's digest: %q", res.Header().Get("Docker-Content-Digest"))
	}
	pulledManifest(w, m)
	pulledLayer(w, layer)
	// The same push again changes nothing and is recorded as a push.
	w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/team/app/manifests/v1", m, "Content-Type", manifestType), "push again")
	if pushed, moved := w.facts("registry.manifest_pushed"), w.facts("registry.tag_moved"); len(pushed) != 2 || len(moved) != 1 || moved[0]["previous"] != "" {
		t.Errorf("the ledger: pushed %v, moved %v", pushed, moved)
	}
	if made := w.facts("registry.repository_created"); len(made) != 1 || made[0]["repository"] != "team/app" {
		t.Errorf("repositories made: %v", made)
	}
}

// pushInParts sends the layer as a client that sends parts does, one of them to the wrong place.
func pushInParts(w *world, layer string) {
	t := w.t
	t.Helper()
	d := digestOf(layer)
	res := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/team/app/blobs/uploads/", ""), "start an upload")
	at := res.Header().Get("Location")
	res = w.want(http.StatusAccepted, w.ask("developer", http.MethodPatch, at, layer[:20000], "Content-Range", "0-19999"), "the first part")
	if res.Header().Get("Range") != "0-19999" {
		t.Errorf("the range: %q", res.Header().Get("Range"))
	}
	res = w.want(http.StatusRequestedRangeNotSatisfiable, w.ask("developer", http.MethodPatch, at, layer[100:], "Content-Range", "100-59999"), "a part at the wrong place")
	if res.Header().Get("Range") != "0-19999" {
		t.Errorf("where the upload is: %q", res.Header().Get("Range"))
	}
	res = w.want(http.StatusNoContent, w.ask("developer", http.MethodGet, at, ""), "how far the upload is")
	if res.Header().Get("Range") != "0-19999" {
		t.Errorf("how far: %q", res.Header().Get("Range"))
	}
	w.want(http.StatusAccepted, w.ask("developer", http.MethodPatch, at, layer[20000:40000]), "the second part")
	w.want(http.StatusBadRequest, w.ask("developer", http.MethodPut, at, ""), "an end with no digest")
	res = w.want(http.StatusCreated, w.ask("developer", http.MethodPut, at+"?digest="+d, layer[40000:]), "the last part and the end")
	if res.Header().Get("Docker-Content-Digest") != d || res.Header().Get("Location") != "/v2/acme/team/app/blobs/"+d {
		t.Errorf("the headers: %v", res.Header())
	}
	w.want(http.StatusNotFound, w.ask("developer", http.MethodGet, at, ""), "an ended upload")
}

// pulledManifest asks for the manifest by its tag and its digest.
func pulledManifest(w *world, m string) {
	t := w.t
	t.Helper()
	for _, ref := range []string{"v1", digestOf(m)} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			res := w.want(http.StatusOK, w.ask("viewer", method, "/v2/acme/team/app/manifests/"+ref, ""), method+" the manifest "+ref)
			if res.Header().Get("Content-Type") != manifestType || res.Header().Get("Docker-Content-Digest") != digestOf(m) || res.Header().Get("Content-Length") != strconv.Itoa(len(m)) {
				t.Errorf("the headers of %s %s: %v", method, ref, res.Header())
			}
			if method == http.MethodGet && res.Body.String() != m {
				t.Errorf("the manifest came back as %q", res.Body.String())
			}
		}
	}
}

// pulledLayer pulls the layer whole, asks for it and takes a range of it.
func pulledLayer(w *world, layer string) {
	t := w.t
	t.Helper()
	d := digestOf(layer)
	res := w.want(http.StatusOK, w.ask("viewer", http.MethodGet, "/v2/acme/team/app/blobs/"+d, ""), "pull the layer")
	if res.Body.String() != layer {
		t.Errorf("the layer came back with %d bytes", res.Body.Len())
	}
	res = w.want(http.StatusOK, w.ask("viewer", http.MethodHead, "/v2/acme/team/app/blobs/"+d, ""), "ask for the layer")
	if res.Header().Get("Content-Length") != strconv.Itoa(len(layer)) || res.Body.Len() != 0 {
		t.Errorf("HEAD: %v, %d bytes", res.Header(), res.Body.Len())
	}
	res = w.want(http.StatusPartialContent, w.ask("viewer", http.MethodGet, "/v2/acme/team/app/blobs/"+d, "", "Range", "bytes=10-29"), "a range")
	if res.Body.String() != layer[10:30] || res.Header().Get("Content-Range") != "bytes 10-29/"+strconv.Itoa(len(layer)) {
		t.Errorf("the range: %q, %q", res.Body.String(), res.Header().Get("Content-Range"))
	}
	w.want(http.StatusRequestedRangeNotSatisfiable, w.ask("viewer", http.MethodGet, "/v2/acme/team/app/blobs/"+d, "", "Range", "bytes=999999-"), "a range past the end")
}
