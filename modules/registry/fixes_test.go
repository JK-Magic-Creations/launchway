package registry_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/registryfix/registryfixdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry"
)

// setApart sets apart the objects of a kind that the module holds, as blob storage does with one it cannot vouch for.
func (w *world) setApart(kind string) {
	w.t.Helper()
	w.later(0)
	if err := wall.InOrg(w.t.Context(), w.acme, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		n, err := registryfixdb.New(tx).SetApart(ctx, kind)
		if err == nil && n == 0 {
			w.t.Fatalf("there is no %s to set apart", kind)
		}
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
}

// contents counts what the registry keeps for acme.
func (w *world) contents() int64 {
	w.t.Helper()
	var n int64
	if err := wall.InOrg(w.t.Context(), w.acme, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		n, err = registryfixdb.New(tx).ContentsOf(ctx)
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// A blob or a manifest that can no longer be read is said not to be there, so it is sent again, and that repairs it.
func TestPushingAgainRepairsWhatCanNoLongerBeRead(t *testing.T) {
	w := newWorld(t)
	m := w.pushImage("developer", "acme/app", "v1", `{}`, "one")
	layer, at := digestOf("one"), "/v2/acme/app/blobs/"
	w.setApart(registry.KindBlob)
	w.want(http.StatusNotFound, w.ask("viewer", http.MethodHead, at+layer, ""), "a blob that cannot be read")
	mounted := w.ask("developer", http.MethodPost, "/v2/acme/other/blobs/uploads/?mount="+layer+"&from=acme/app", "")
	w.want(http.StatusAccepted, mounted, "a blob that cannot be read is not mounted")
	w.want(http.StatusBadRequest, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/v2", m, "Content-Type", manifestType), "a manifest that names it")
	w.pushBlob("developer", "acme/app", `{}`)
	w.pushBlob("developer", "acme/app", "one")
	if got := w.want(http.StatusOK, w.ask("viewer", http.MethodGet, at+layer, ""), "the blob sent again"); got.Body.String() != "one" {
		t.Errorf("the blob is %q", got.Body.String())
	}
	w.setApart(registry.KindManifest)
	w.want(http.StatusNotFound, w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/v1", ""), "a manifest that cannot be read")
	w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/v1", m, "Content-Type", manifestType), "the manifest sent again")
	if got := w.want(http.StatusOK, w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/v1", ""), "the manifest"); got.Body.String() != m {
		t.Errorf("the manifest is %q", got.Body.String())
	}
}

// Slow senders hold little memory each: as many as an Organization's requests can be do not keep the next one out.
func TestSlowUploadsDoNotTakeAllTheMemoryForUploads(t *testing.T) {
	w := newWorld(t)
	release := w.holdUploads(12)
	w.pushBlob("developer", "acme/app", "one more")
	release()
}

// holdUploads starts n uploads and holds each in the middle of its body, all under way at once. What it answers lets them end and
// holds each to being taken.
func (w *world) holdUploads(n int) (release func()) {
	w.t.Helper()
	held := make([]*heldBody, n)
	answered := make(chan *httptest.ResponseRecorder, n)
	for i := range held {
		at := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start").Header().Get("Location")
		b := &heldBody{reading: make(chan struct{}), release: make(chan struct{}), rest: strings.NewReader("slow")}
		held[i] = b
		go func() { answered <- w.send("developer", http.MethodPatch, at, b) }()
		select {
		case <-b.reading:
		case res := <-answered:
			w.t.Fatalf("upload %d of those at once was answered before its body was read: %d %q", i, res.Code, res.Body.String())
		}
	}
	return func() {
		w.t.Helper()
		for _, b := range held {
			close(b.release)
		}
		for range held {
			w.want(http.StatusAccepted, <-answered, "a slow part")
		}
	}
}

// leavingBody removes the caller once part of the body has been read.
type leavingBody struct {
	rest   io.Reader
	after  int
	read   int
	remove func()
}

func (b *leavingBody) Read(p []byte) (int, error) {
	n, err := b.rest.Read(p)
	if b.read += n; b.read >= b.after && b.remove != nil {
		b.remove()
		b.remove = nil
	}
	return n, err
}

// One removed in the middle of a long part is refused before the part is all taken.
func TestOneRemovedDuringALongBodyIsRefused(t *testing.T) {
	w := newWorld(t)
	at := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start").Header().Get("Location")
	body := &leavingBody{rest: strings.NewReader(strings.Repeat("x", 4<<20)), after: 3 << 19, remove: func() { w.remove("developer") }}
	res := w.want(http.StatusForbidden, w.send("developer", http.MethodPatch, at, body), "a part whose sender was removed")
	if code(res) != "DENIED" || body.read >= 4<<20 {
		t.Errorf("%q after %d bytes", code(res), body.read)
	}
}

// A last part that says it starts elsewhere is refused, and the upload goes on.
func TestALastPartAtTheWrongPlaceKeepsTheUpload(t *testing.T) {
	w := newWorld(t)
	at := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start").Header().Get("Location")
	w.want(http.StatusAccepted, w.ask("developer", http.MethodPatch, at, "first "), "the first part")
	end := at + "?digest=" + digestOf("first last")
	res := w.want(http.StatusRequestedRangeNotSatisfiable, w.ask("developer", http.MethodPut, end, "last", "Content-Range", "2-5"), "a last part elsewhere")
	if res.Header().Get("Range") != "0-5" {
		t.Errorf("where the upload is: %q", res.Header().Get("Range"))
	}
	w.want(http.StatusCreated, w.ask("developer", http.MethodPut, end, "last", "Content-Range", "6-9"), "the last part")
}

// A manifest may not name more than the statements of one unit can take.
func TestTheMostAManifestNamesIsBounded(t *testing.T) {
	w := newWorld(t)
	ctx := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	if err := w.cell.SetModuleSetting(ctx, w.acme.Organization(), "registry", "max_manifest_descriptors", "3001"); err == nil {
		t.Error("a manifest of 3001 was allowed")
	}
}

// Fewer tags allowed than a manifest has does not keep it from being deleted.
func TestAManifestWithMoreTagsThanAreNowAllowedIsDeleted(t *testing.T) {
	w := newWorld(t)
	m := w.pushImage("owner", "acme/app", "v1", `{}`, "one")
	w.want(http.StatusCreated, w.ask("owner", http.MethodPut, "/v2/acme/app/manifests/v2", m, "Content-Type", manifestType), "a second tag")
	w.set("max_tags", "1")
	w.want(http.StatusAccepted, w.ask("owner", http.MethodDelete, "/v2/acme/app/manifests/"+digestOf(m), ""), "delete the manifest")
	w.want(http.StatusNotFound, w.ask("owner", http.MethodGet, "/v2/acme/app/manifests/v2", ""), "its tag")
}

// More than one batch that is due is collected at once, not a batch a day.
func TestAllThatIsDueIsCollectedAtOnce(t *testing.T) {
	w := newWorld(t)
	var digests []string
	for i := range 205 {
		digests = append(digests, w.pushBlob("developer", "acme/app", "layer "+strconv.Itoa(i)))
	}
	w.later(26 * time.Hour)
	for _, d := range digests {
		w.want(http.StatusNotFound, w.ask("viewer", http.MethodHead, "/v2/acme/app/blobs/"+d, ""), "a blob nothing names")
	}
}

// A manifest that is refused leaves nothing behind.
func TestARefusedManifestStoresNothing(t *testing.T) {
	w := newWorld(t)
	w.pushBlob("developer", "acme/app", `{}`)
	before := w.contents()
	w.want(http.StatusBadRequest, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/v1", image(`{}`, "never sent"), "Content-Type", manifestType), "a missing layer")
	w.want(http.StatusBadRequest, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/v1", index("never pushed"), "Content-Type", indexType), "a missing child")
	if after := w.contents(); after != before {
		t.Errorf("%d contents after the refusals, %d before", after, before)
	}
}

// An upload that blob storage refuses to start leaves no record.
func TestARefusedStartLeavesNoRecord(t *testing.T) {
	w := newWorld(t, func(c *blob.Config) { c.Grow.MaxOpenUploads = 1 })
	w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "the one upload")
	w.want(http.StatusTooManyRequests, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "one more than may be open")
	if n := w.contents(); n != 1 {
		t.Errorf("%d contents are recorded, want 1", n)
	}
}

// One caller has at most a hundred uploads under way, which leaves the others theirs; manifests do not count, and an Owner sees
// them and ends one.
func TestTheUploadsOfOneCallerAreBounded(t *testing.T) {
	w := newWorld(t)
	var first string
	for i := range 100 {
		res := w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "start "+strconv.Itoa(i))
		if i == 0 {
			first = res.Header().Get("Location")
		}
	}
	res := w.want(http.StatusTooManyRequests, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "one too many")
	if code(res) != "TOOMANYREQUESTS" {
		t.Errorf("the code: %q", code(res))
	}
	w.want(http.StatusAccepted, w.ask("owner", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "another caller")
	w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/v1", `{"schemaVersion":2,"mediaType":"`+indexType+`","manifests":[]}`, "Content-Type", indexType), "a manifest at the cap")

	uploads := "/v1/organizations/acme/registry/uploads"
	if status, body := w.operation("maintainer", http.MethodGet, uploads); status != http.StatusNotFound {
		t.Errorf("a maintainer listing the uploads: %d %s", status, body)
	}
	status, body := w.operation("owner", http.MethodGet, uploads+"?limit=100")
	id := first[strings.LastIndex(first, "/")+1:]
	if status != http.StatusOK || !strings.Contains(body, id) {
		t.Fatalf("an owner listing the uploads: %d %s", status, body)
	}
	if status, body = w.operation("owner", http.MethodDelete, uploads+"/"+id); status != http.StatusNoContent {
		t.Fatalf("an owner ending an upload: %d %s", status, body)
	}
	w.want(http.StatusNotFound, w.ask("developer", http.MethodPatch, first, "more"), "the upload that was ended")
	w.want(http.StatusAccepted, w.ask("developer", http.MethodPost, "/v2/acme/app/blobs/uploads/", ""), "room again")
	if ended := w.facts("registry.upload_ended"); len(ended) != 1 || ended[0]["repository"] != "app" {
		t.Errorf("the ledger: %v", ended)
	}
}

// operation sends an operation of the contract at any address.
func (w *world) operation(token, method, path string) (int, string) {
	w.t.Helper()
	req := httptest.NewRequestWithContext(w.t.Context(), method, path, http.NoBody)
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	w.api.ServeHTTP(res, req)
	return res.Code, res.Body.String()
}
