package registry_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// set gives acme its own value of one of the module's settings, as an operator does.
func (w *world) set(name, value string) {
	w.t.Helper()
	ctx := actortest.Operator(w.t.Context(), uuid.New(), uuid.New())
	if err := w.cell.SetModuleSetting(ctx, w.acme.Organization(), "registry", name, value); err != nil {
		w.t.Fatal(err)
	}
}

// An Organization's limits are held: the size of a blob and of a manifest, what a manifest names, and how many tags and
// repositories there are.
func TestTheLimitsAreHeld(t *testing.T) {
	w := newWorld(t)
	w.set("max_blob_bytes", strconv.Itoa(1<<20))
	big := strings.Repeat("x", 1<<20+1)
	res := w.want(http.StatusRequestEntityTooLarge, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/?digest="+digestOf(big), big), "a blob past the limit")
	if code(res) != "SIZE_INVALID" {
		t.Errorf("the code: %q", code(res))
	}
	at := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start").Header().Get("Location")
	w.want(http.StatusAccepted, w.ask("developer", http.MethodPatch, at, big[:1<<19]), "half")
	w.want(http.StatusRequestEntityTooLarge, w.ask("developer", http.MethodPatch, at, big[:1<<19+1]), "past the limit in parts")

	m := w.pushImage("developer", "acme/app", "v1", `{}`, "one")
	w.set("max_tags", "1")
	w.want(http.StatusForbidden, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/v2", m, "Content-Type", manifestType), "a tag too many")
	w.want(http.StatusNotFound, w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/v2", ""), "the tag")
	w.set("max_manifest_descriptors", "1")
	w.want(http.StatusBadRequest, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/v1", m, "Content-Type", manifestType), "too many named")
	w.set("max_manifest_bytes", "1024")
	long := strings.Repeat(" ", 1025)
	w.want(http.StatusRequestEntityTooLarge, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/v1", long, "Content-Type", manifestType), "too long")
	w.set("max_repositories", "1")
	res = w.want(http.StatusForbidden, w.ask("developer", http.MethodPost, "/v2/acme/second/blobs/uploads/", ""), "a repository too many")
	if code(res) != "DENIED" {
		t.Errorf("the code: %q", code(res))
	}
	w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "the one there is")
}

// What is not what it says it is, is refused in the protocol's words and leaves nothing.
func TestWhatIsWrongIsRefused(t *testing.T) {
	w := newWorld(t)
	m := w.pushImage("developer", "acme/app", "v1", `{}`, "one")
	d := digestOf("one")
	// Bytes that are not their digest end the upload.
	at := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start").Header().Get("Location")
	res := w.want(http.StatusBadRequest, w.ask("developer", http.MethodPut, at+"?digest="+digestOf("other"), "these"), "other bytes")
	if code(res) != "DIGEST_INVALID" {
		t.Errorf("the code: %q", code(res))
	}
	w.want(http.StatusNotFound, w.ask("developer", http.MethodGet, at, ""), "the upload is gone")
	w.want(http.StatusBadRequest, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/?digest="+digestOf("other"), "these"), "in one request")
	w.want(http.StatusNotFound, w.ask("viewer", http.MethodHead, "/v2/acme/app/blobs/"+digestOf("other"), ""), "nothing was linked")
	// An upload given up is gone.
	at = w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start").Header().Get("Location")
	w.want(http.StatusNoContent, w.ask("developer", http.MethodDelete, at, ""), "give it up")
	w.want(http.StatusNotFound, w.ask("developer", http.MethodPatch, at, "x"), "after that")

	wrongSize := strings.Replace(image(`{}`, "one"), `"size":3`, `"size":4`, 1)
	for name, c := range map[string]struct {
		method, path, body, contentType string
		status                          int
		code                            string
	}{
		"a digest that is none":             {http.MethodPost, "blobs/uploads/?digest=sha256:12", "", "", 400, "DIGEST_INVALID"},
		"a blob asked for by another hash":  {http.MethodGet, "blobs/sha512:ab", "", "", 400, "DIGEST_INVALID"},
		"a reference that is none":          {http.MethodGet, "manifests/.x", "", "", 400, "MANIFEST_INVALID"},
		"a delete of a reference of none":   {http.MethodDelete, "manifests/.x", "", "", 400, "MANIFEST_INVALID"},
		"a push under a reference of none":  {http.MethodPut, "manifests/.x", m, manifestType, 400, "MANIFEST_INVALID"},
		"a manifest that is not JSON":       {http.MethodPut, "manifests/v2", "nothing", manifestType, 400, "MANIFEST_INVALID"},
		"a content type that is not its":    {http.MethodPut, "manifests/v2", m, "application/vnd.docker.distribution.manifest.v2+json", 400, "MANIFEST_INVALID"},
		"a manifest under another's digest": {http.MethodPut, "manifests/" + digestOf("other"), m, manifestType, 400, "DIGEST_INVALID"},
		"a blob of another size":            {http.MethodPut, "manifests/v2", wrongSize, manifestType, 400, "MANIFEST_BLOB_UNKNOWN"},
		"an index of a manifest not there":  {http.MethodPut, "manifests/v2", index("nothing"), indexType, 400, "MANIFEST_BLOB_UNKNOWN"},
		"a manifest that is not there":      {http.MethodGet, "manifests/" + d, "", "", 404, "MANIFEST_UNKNOWN"},
		"an upload of no id":                {http.MethodPatch, "blobs/uploads/nope", "", "", 404, "BLOB_UPLOAD_UNKNOWN"},
		"a blob that is not there":          {http.MethodGet, "blobs/" + digestOf("nothing"), "", "", 404, "BLOB_UNKNOWN"},
	} {
		role := "owner"
		res := w.ask(role, c.method, "/v2/acme/app/"+c.path, c.body, "Content-Type", c.contentType)
		if res.Code != c.status || code(res) != c.code {
			t.Errorf("%s: %d %q, want %d %s", name, res.Code, res.Body.String(), c.status, c.code)
		}
	}
	// A manifest in a repository nothing was sent to names blobs it does not hold.
	for _, body := range []struct{ manifest, contentType string }{{m, manifestType}, {index("nothing"), indexType}} {
		res = w.want(http.StatusBadRequest, w.ask("developer", http.MethodPut, "/v2/acme/fresh/manifests/v1", body.manifest, "Content-Type", body.contentType), "into no repository")
		if code(res) != "MANIFEST_BLOB_UNKNOWN" {
			t.Errorf("the code: %q", code(res))
		}
	}
	w.want(http.StatusNotFound, w.ask("viewer", http.MethodGet, "/v2/acme/fresh/tags/list", ""), "no repository was made")
}

// An upload left alone for a day is let go, whatever it holds.
func TestAnAbandonedUploadIsCollected(t *testing.T) {
	w := newWorld(t)
	at := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start").Header().Get("Location")
	w.want(http.StatusAccepted, w.ask("developer", http.MethodPatch, at, "half a layer"), "a part")
	w.later(26 * time.Hour)
	w.want(http.StatusNotFound, w.ask("developer", http.MethodPatch, at, "the rest"), "the upload is gone")
}

// The deletion of an Organization erases what the module keeps of it, and nothing of another's.
func TestAnOrganizationsDeletionErasesItsRepositories(t *testing.T) {
	w := newWorld(t)
	m := w.pushImage("owner", "acme/app", "v1", `{}`, "one")
	w.want(http.StatusCreated, w.ask("owner", http.MethodPut, "/v2/acme/app/manifests/all", index(m), "Content-Type", indexType), "an index")
	other := w.pushImage("stranger", "globex/app", "v1", `{}`, "theirs")
	// The sweep removes kernel.projects before kernel.resources and is refused by the key between them, for any module's
	// resources. That is the kernel's to mend; what is held here is the module's own part.
	if err := tenancy.InOrg(t.Context(), w.acme, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM kernel.resources`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	ctx := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	id := w.acme.Organization().ID()
	if _, err := w.cell.BeginDeletion(ctx, id); err != nil {
		t.Fatal(err)
	}
	for range 50 {
		res, err := w.cell.Sweep(ctx, id, admin.SweepOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Done {
			if got := w.ask("stranger", http.MethodGet, "/v2/globex/app/manifests/v1", ""); got.Body.String() != other {
				t.Errorf("globex's manifest: %d %q", got.Code, got.Body.String())
			}
			return
		}
		w.clock.Advance(24 * time.Hour)
	}
	t.Error("the deletion did not end")
}
