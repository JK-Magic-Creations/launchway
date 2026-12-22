package registry_test

import (
	"net/http"
	"strings"
	"testing"
)

// Another Organization's blob is never shown: not by its digest, not by mounting it, and every way of asking is refused the same
// whether the thing is there or not.
func TestNothingOfAnotherOrganizationIsShown(t *testing.T) {
	w := newWorld(t)
	only := "a layer only acme holds"
	m := w.pushImage("developer", "acme/app", "v1", `{"a":1}`, only)
	d := digestOf(only)
	absent := digestOf("nobody holds this")

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, path := range []string{"blobs/" + d, "manifests/v1", "manifests/" + digestOf(m), "tags/list"} {
			there := w.ask("stranger", method, "/v2/acme/app/"+path, "")
			gone := w.ask("stranger", method, "/v2/acme/nothing/"+path, "")
			nowhere := w.ask("stranger", method, "/v2/initech/app/"+path, "")
			if there.Code != http.StatusNotFound || gone.Code != there.Code || nowhere.Code != there.Code ||
				gone.Body.String() != there.Body.String() || nowhere.Body.String() != there.Body.String() {
				t.Errorf("%s %s: %d %q, a repository that is not there %d %q, an Organization that is not there %d %q", method, path,
					there.Code, there.Body.String(), gone.Code, gone.Body.String(), nowhere.Code, nowhere.Body.String())
			}
		}
		// The same digest in the stranger's own Organization, held by acme or by nobody, is unknown either way.
		w.pushBlob("stranger", "globex/app", "something of globex")
		held := w.ask("stranger", method, "/v2/globex/app/blobs/"+d, "")
		free := w.ask("stranger", method, "/v2/globex/app/blobs/"+absent, "")
		if held.Code != http.StatusNotFound || free.Code != held.Code || held.Body.String() != free.Body.String() {
			t.Errorf("%s of a digest acme holds: %d %q, one nobody holds: %d %q", method, held.Code, held.Body.String(), free.Code, free.Body.String())
		}
	}

}

// A mount of another Organization's blob makes nothing: it begins an upload as a mount of nothing does, a manifest cannot name the
// blob, and an upload of the Organization is not reached through another's address.
func TestAnotherOrganizationsBlobIsNotMountedNorItsUploadReached(t *testing.T) {
	w := newWorld(t)
	only := "a layer only acme holds"
	m := w.pushImage("developer", "acme/app", "v1", `{"a":1}`, only)
	d := digestOf(only)
	w.pushBlob("stranger", "globex/app", "something of globex")

	// A mount of another Organization's blob, and of one that is not there, begin an ordinary upload, with or without rights there.
	for _, token := range []string{"stranger", "both"} {
		for _, from := range []string{"acme/app", "acme/nothing", "globex/nothing", "initech/app", "../acme/app", ""} {
			res := w.want(http.StatusAccepted, w.ask(token, http.MethodPost, "/v2/globex/app/blobs/uploads/?mount="+d+"&from="+from, ""), token+" mounting from "+from)
			if res.Header().Get("Docker-Content-Digest") != "" || !strings.HasPrefix(res.Header().Get("Location"), "/v2/globex/app/blobs/uploads/") {
				t.Errorf("mounting from %q: %v", from, res.Header())
			}
		}
	}
	w.want(http.StatusNotFound, w.ask("both", http.MethodHead, "/v2/globex/app/blobs/"+d, ""), "the digest after the mounts")
	// A manifest of globex cannot name it either.
	w.pushBlob("stranger", "globex/app", `{"a":1}`)
	res := w.want(http.StatusBadRequest, w.ask("stranger", http.MethodPut, "/v2/globex/app/manifests/v1", m, "Content-Type", manifestType), "a manifest naming acme's layer")
	if code(res) != "MANIFEST_BLOB_UNKNOWN" {
		t.Errorf("the code: %q", code(res))
	}
	// An upload of acme is not reached through globex's address, nor through another repository of acme.
	at := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start").Header().Get("Location")
	id := at[strings.LastIndex(at, "/")+1:]
	w.pushBlob("developer", "acme/other", "x")
	for _, path := range []string{"/v2/globex/app/blobs/uploads/", "/v2/acme/other/blobs/uploads/", "/v2/acme/nothing/blobs/uploads/"} {
		for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
			w.want(http.StatusNotFound, w.ask("both", method, path+id, "bytes"), method+" "+path)
		}
	}
	w.want(http.StatusNoContent, w.ask("developer", http.MethodGet, at, ""), "the upload is untouched")
}

// What a caller may do is what their role says: a reader pulls and no more, a pusher does not delete, and one who only deletes does
// not push. A caller with no credential is asked for one.
func TestACallerDoesWhatTheirPermissionsAllow(t *testing.T) {
	w := newWorld(t)
	m := w.pushImage("developer", "acme/app", "v1", `{}`, "layer")
	at := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start").Header().Get("Location")
	for _, c := range []struct{ token, method, path string }{
		{"viewer", http.MethodPost, "/v2/acme/app/blobs/uploads/"},
		{"viewer", http.MethodPost, "/v2/acme/app/blobs/uploads/?digest=" + digestOf("x")},
		{"viewer", http.MethodGet, at}, {"viewer", http.MethodPatch, at}, {"viewer", http.MethodPut, at + "?digest=" + digestOf("")}, {"viewer", http.MethodDelete, at},
		{"viewer", http.MethodPut, "/v2/acme/app/manifests/v2"}, {"viewer", http.MethodDelete, "/v2/acme/app/manifests/v1"},
		{"developer", http.MethodDelete, "/v2/acme/app/manifests/v1"}, {"developer", http.MethodDelete, "/v2/acme/app/manifests/" + digestOf(m)},
		{"maintainer", http.MethodPut, "/v2/acme/app/manifests/v2"}, {"maintainer", http.MethodPost, "/v2/acme/app/blobs/uploads/"},
	} {
		body := m
		if c.method == http.MethodDelete || c.method == http.MethodGet {
			body = ""
		}
		res := w.ask(c.token, c.method, c.path, body, "Content-Type", manifestType)
		if res.Code != http.StatusForbidden || code(res) != "DENIED" {
			t.Errorf("%s %s %s: %d %q", c.token, c.method, c.path, res.Code, res.Body.String())
		}
	}
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/v2/acme/app/tags/list"}, {http.MethodGet, "/v2/acme/app/manifests/v1"}, {http.MethodGet, "/v2/acme/app/blobs/" + digestOf("layer")},
		{http.MethodPost, "/v2/acme/app/blobs/uploads/"}, {http.MethodPut, "/v2/acme/app/manifests/v1"},
	} {
		res := w.ask("", c.method, c.path, "")
		if res.Code != http.StatusUnauthorized || !strings.HasPrefix(res.Header().Get("WWW-Authenticate"), "Basic ") {
			t.Errorf("%s %s with no credential: %d %v", c.method, c.path, res.Code, res.Header())
		}
		if res = w.ask("wrong", c.method, c.path, ""); res.Code != http.StatusUnauthorized {
			t.Errorf("%s %s with a wrong token: %d", c.method, c.path, res.Code)
		}
	}
	// A method nothing serves is refused only after the caller is let in, and says nothing to one who is not.
	res := w.want(http.StatusMethodNotAllowed, w.ask("viewer", http.MethodDelete, "/v2/acme/app/blobs/"+digestOf("layer"), ""), "delete a blob")
	if res.Header().Get("Allow") != "GET, HEAD" || code(res) != "UNSUPPORTED" {
		t.Errorf("the refusal: %v %q", res.Header().Get("Allow"), res.Body.String())
	}
	w.want(http.StatusNotFound, w.ask("stranger", http.MethodDelete, "/v2/acme/app/blobs/"+digestOf("layer"), ""), "delete a blob as a stranger")
}

// Words of the protocol's own addresses are names a repository may have, or hold, and each address is read one way.
func TestNamesThatAreWordsOfTheProtocol(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{
		"blobs", "manifests", "tags", "uploads", "referrers", "list", "blobs/uploads", "tags/list", "a/blobs/uploads", "manifests/blobs",
		"blobs/uploads/blobs/uploads", "a/manifests/latest", "v2/acme",
	} {
		content := "the layer of " + name
		m := w.pushImage("owner", "acme/"+name, "latest", `{}`, content)
		if res := w.ask("owner", http.MethodGet, "/v2/acme/"+name+"/manifests/latest", ""); res.Code != http.StatusOK || res.Body.String() != m {
			t.Errorf("%s: the manifest: %d %q", name, res.Code, res.Body.String())
		}
		if res := w.ask("owner", http.MethodGet, "/v2/acme/"+name+"/blobs/"+digestOf(content), ""); res.Code != http.StatusOK || res.Body.String() != content {
			t.Errorf("%s: the blob: %d %q", name, res.Code, res.Body.String())
		}
		res := w.want(http.StatusOK, w.ask("owner", http.MethodGet, "/v2/acme/"+name+"/tags/list", ""), name+": the tags")
		if res.Body.String() != `{"name":"acme/`+name+`","tags":["latest"]}` {
			t.Errorf("%s: %s", name, res.Body.String())
		}
		at := w.want(http.StatusAccepted, w.ask("owner", http.MethodPost, "/v2/acme/"+name+"/blobs/uploads/", ""), name+": an upload").Header().Get("Location")
		w.want(http.StatusNoContent, w.ask("owner", http.MethodGet, at, ""), name+": how far")
	}
	for _, name := range []string{"Upper", "a..b", "a/", "-a", "a//b", "_catalog", strings.Repeat("a", 256)} {
		res := w.ask("owner", http.MethodPost, "/v2/acme/"+name+"/blobs/uploads/", "")
		if res.Code == http.StatusAccepted || res.Code >= 500 {
			t.Errorf("a repository named %q: %d %q", name, res.Code, res.Body.String())
		}
	}
}
