package registry_test

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// A tag moves from one manifest to another, each move is recorded with what it named before, and the tags are listed in pages.
func TestTagsMoveAndAreListed(t *testing.T) {
	w := newWorld(t)
	one := w.pushImage("developer", "acme/app", "latest", `{"n":1}`, "one")
	two := w.pushImage("developer", "acme/app", "latest", `{"n":2}`, "two")
	if res := w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/latest", ""); res.Body.String() != two {
		t.Errorf("latest is %q", res.Body.String())
	}
	if res := w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/"+digestOf(one), ""); res.Body.String() != one {
		t.Errorf("the first by its digest: %d", res.Code)
	}
	moved := w.facts("registry.tag_moved")
	if len(moved) != 2 || moved[1]["previous"] != digestOf(one) || moved[1]["digest"] != digestOf(two) || moved[1]["tag"] != "latest" || moved[1]["repository"] != "app" {
		t.Errorf("the moves: %v", moved)
	}
	for _, tag := range []string{"b", "c", "A"} {
		w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/"+tag, two, "Content-Type", manifestType), "tag "+tag)
	}
	res := w.want(http.StatusOK, w.ask("viewer", http.MethodGet, "/v2/acme/app/tags/list?n=2", ""), "a page")
	if res.Body.String() != `{"name":"acme/app","tags":["A","b"]}` || res.Header().Get("Link") != `</v2/acme/app/tags/list?last=b&n=2>; rel="next"` {
		t.Errorf("the first page: %s %q", res.Body.String(), res.Header().Get("Link"))
	}
	res = w.want(http.StatusOK, w.ask("viewer", http.MethodGet, "/v2/acme/app/tags/list?last=b&n=2", ""), "the next page")
	if res.Body.String() != `{"name":"acme/app","tags":["c","latest"]}` || res.Header().Get("Link") != "" {
		t.Errorf("the second page: %s %q", res.Body.String(), res.Header().Get("Link"))
	}
	for _, query := range []string{"n=-1", "n=x", "last=a%2Fb"} {
		w.want(http.StatusBadRequest, w.ask("viewer", http.MethodGet, "/v2/acme/app/tags/list?"+query, ""), query)
	}
	if res = w.ask("viewer", http.MethodGet, "/v2/acme/app/tags/list?n=0", ""); res.Body.String() != `{"name":"acme/app","tags":[]}` {
		t.Errorf("none asked for: %s", res.Body.String())
	}
}

// Two pushes of one tag at a time end with one of them, both recorded, and a reader sees one of the two whole the entire time.
func TestTwoPushesOfOneTagAtATime(t *testing.T) {
	w := newWorld(t)
	first := w.pushImage("developer", "acme/app", "latest", `{"n":0}`, "zero")
	w.pushBlob("developer", "acme/app", `{"n":1}`)
	w.pushBlob("developer", "acme/app", `{"n":2}`)
	one, two := image(`{"n":1}`, "zero"), image(`{"n":2}`, "zero")
	for round := range 5 {
		var wg sync.WaitGroup
		for _, m := range []string{one, two} {
			wg.Go(func() {
				if res := w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/latest", m, "Content-Type", manifestType); res.Code != http.StatusCreated {
					t.Errorf("round %d: %d %q", round, res.Code, res.Body.String())
				}
			})
		}
		wg.Go(func() {
			for range 5 {
				res := w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/latest", "")
				if res.Code != http.StatusOK || (res.Body.String() != first && res.Body.String() != one && res.Body.String() != two) {
					t.Errorf("round %d: a reader saw %d %q", round, res.Code, res.Body.String())
				}
			}
		})
		wg.Wait()
	}
	if n := len(w.facts("registry.manifest_pushed")); n != 11 {
		t.Errorf("%d pushes recorded, want 11", n)
	}
	// Each move says what the tag named before it: the moves form one chain.
	moved := w.facts("registry.tag_moved")
	for i := 1; i < len(moved); i++ {
		if moved[i]["previous"] != moved[i-1]["digest"] {
			t.Errorf("move %d came from %v, after %v", i, moved[i]["previous"], moved[i-1]["digest"])
		}
	}
}

// A manifest goes by its tag or with all its tags by its digest; one an index names stays until the index is gone.
func TestDeletingTagsAndManifests(t *testing.T) {
	w := newWorld(t)
	m := w.pushImage("developer", "acme/app", "v1", `{}`, "layer")
	w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/v2", m, "Content-Type", manifestType), "a second tag")
	idx := index(m)
	w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/all", idx, "Content-Type", indexType), "an index")
	res := w.want(http.StatusOK, w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/all", ""), "the index")
	if res.Header().Get("Content-Type") != indexType || res.Body.String() != idx {
		t.Errorf("the index: %v", res.Header())
	}
	w.want(http.StatusAccepted, w.ask("maintainer", http.MethodDelete, "/v2/acme/app/manifests/v1", ""), "delete a tag")
	w.want(http.StatusNotFound, w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/v1", ""), "the tag")
	w.want(http.StatusOK, w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/v2", ""), "the other tag")
	res = w.want(http.StatusForbidden, w.ask("maintainer", http.MethodDelete, "/v2/acme/app/manifests/"+digestOf(m), ""), "delete a manifest an index names")
	if !strings.Contains(res.Body.String(), "index") {
		t.Errorf("why: %s", res.Body.String())
	}
	w.want(http.StatusAccepted, w.ask("owner", http.MethodDelete, "/v2/acme/app/manifests/"+digestOf(idx), ""), "delete the index")
	w.want(http.StatusAccepted, w.ask("owner", http.MethodDelete, "/v2/acme/app/manifests/"+digestOf(m), ""), "delete the manifest")
	for _, ref := range []string{"v2", "all", digestOf(m), digestOf(idx)} {
		res = w.want(http.StatusNotFound, w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/"+ref, ""), "gone "+ref)
		if code(res) != "MANIFEST_UNKNOWN" {
			t.Errorf("%s: %q", ref, code(res))
		}
	}
	w.want(http.StatusNotFound, w.ask("owner", http.MethodDelete, "/v2/acme/app/manifests/v2", ""), "delete what is gone")
	w.want(http.StatusNotFound, w.ask("owner", http.MethodDelete, "/v2/acme/nothing/manifests/v2", ""), "delete in no repository")
	if tags, manifests := w.facts("registry.tag_deleted"), w.facts("registry.manifest_deleted"); len(tags) != 3 || len(manifests) != 2 {
		t.Errorf("recorded: %d tags, %d manifests deleted", len(tags), len(manifests))
	}
}

// A blob a manifest names stays for good; one nothing names stays a day, then is no longer shown, and is removed a day after that.
// Its bytes are given back to blob storage.
func TestWhatNothingNamesIsCollected(t *testing.T) {
	w := newWorld(t)
	m := w.pushImage("developer", "acme/app", "v1", `{}`, "kept")
	loose := w.pushBlob("developer", "acme/app", "loose")
	head := func(digest string) int {
		return w.ask("viewer", http.MethodHead, "/v2/acme/app/blobs/"+digest, "").Code
	}
	w.later(26 * time.Hour)
	if head(loose) != http.StatusNotFound || head(digestOf("kept")) != http.StatusOK {
		t.Errorf("after a day: the loose blob %d, the named one %d", head(loose), head(digestOf("kept")))
	}
	if got := w.holders(); got != 4 {
		t.Errorf("after a day %d objects are held, want the config, the layer, the loose blob and the manifest", got)
	}
	w.later(26 * time.Hour)
	if got := w.holders(); got != 3 {
		t.Errorf("after two days %d objects are held, want 3", got)
	}
	w.want(http.StatusAccepted, w.ask("owner", http.MethodDelete, "/v2/acme/app/manifests/"+digestOf(m), ""), "delete the manifest")
	for range 3 {
		w.later(26 * time.Hour)
	}
	if head(digestOf("kept")) != http.StatusNotFound || w.holders() != 0 {
		t.Errorf("after the delete: %d, %d objects held", head(digestOf("kept")), w.holders())
	}
}

// A blob a push was just told is there is not taken from it: the manifest that names it takes it back, even once the collection has
// stopped showing it. Past the day after that, it is gone and the push is told so.
func TestAPushKeepsWhatItWasToldIsThere(t *testing.T) {
	w := newWorld(t)
	w.pushBlob("developer", "acme/app", `{}`)
	layer := w.pushBlob("developer", "acme/app", "slow layer")
	m := image(`{}`, "slow layer")
	w.later(26 * time.Hour)
	w.want(http.StatusNotFound, w.ask("developer", http.MethodHead, "/v2/acme/app/blobs/"+layer, ""), "a marked blob")
	w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/late", m, "Content-Type", manifestType), "the manifest, a day late")
	w.later(72 * time.Hour)
	w.want(http.StatusOK, w.ask("developer", http.MethodHead, "/v2/acme/app/blobs/"+layer, ""), "the layer of the late manifest")

	gone := image(`{}`, "lost layer")
	w.pushBlob("developer", "acme/app", "lost layer")
	w.later(26 * time.Hour)
	w.later(26 * time.Hour)
	res := w.want(http.StatusBadRequest, w.ask("developer", http.MethodPut, "/v2/acme/app/manifests/later", gone, "Content-Type", manifestType), "a manifest two days late")
	if code(res) != "MANIFEST_BLOB_UNKNOWN" {
		t.Errorf("the code: %q", code(res))
	}
}

// A blob mounted in another repository stays there when the first repository's manifests and link are gone.
func TestAMountedBlobOutlivesTheRepositoryItCameFrom(t *testing.T) {
	w := newWorld(t)
	m := w.pushImage("developer", "acme/a", "v1", `{}`, "shared")
	d := digestOf("shared")
	res := w.want(http.StatusCreated, w.ask("developer", http.MethodPost, "/v2/acme/b/blobs/uploads/?mount="+d+"&from=acme/a", ""), "mount")
	if res.Header().Get("Docker-Content-Digest") != d || res.Header().Get("Location") != "/v2/acme/b/blobs/"+d {
		t.Errorf("the mount: %v", res.Header())
	}
	w.want(http.StatusAccepted, w.ask("owner", http.MethodDelete, "/v2/acme/a/manifests/"+digestOf(m), ""), "delete in a")
	w.pushBlob("developer", "acme/b", `{"b":1}`)
	w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/b/manifests/v1", image(`{"b":1}`, "shared"), "Content-Type", manifestType), "push b")
	for range 3 {
		w.later(26 * time.Hour)
	}
	w.want(http.StatusNotFound, w.ask("viewer", http.MethodGet, "/v2/acme/a/blobs/"+d, ""), "gone from a")
	res = w.want(http.StatusOK, w.ask("viewer", http.MethodGet, "/v2/acme/b/blobs/"+d, ""), "pulled from b")
	if res.Body.String() != "shared" {
		t.Errorf("b gives %q", res.Body.String())
	}
	// The row of repository a can go: nothing of b's depends on it.
	w.removeRepository("a")
	w.want(http.StatusOK, w.ask("viewer", http.MethodGet, "/v2/acme/b/blobs/"+d, ""), "after a's row is gone")
}

// Mounting a blob and the collection of its source end one way or the other, whichever comes first and when they run together: the
// mount holds the blob for good, or there was nothing to mount and an ordinary upload begins.
func TestAMountAndTheCollectionOfItsSource(t *testing.T) {
	w := newWorld(t)
	mount := func(d string) int {
		return w.ask("developer", http.MethodPost, "/v2/acme/b/blobs/uploads/?mount="+d+"&from=acme/a", "").Code
	}
	pull := func(d string) int { return w.ask("viewer", http.MethodGet, "/v2/acme/b/blobs/"+d, "").Code }

	// The mount first: the collection then takes the source's link and not the content.
	first := w.pushBlob("developer", "acme/a", "mounted first")
	if got := mount(first); got != http.StatusCreated {
		t.Fatalf("the mount: %d", got)
	}
	w.pushBlob("developer", "acme/b", `{}`)
	w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/b/manifests/v1", image(`{}`, "mounted first"), "Content-Type", manifestType), "name it in b")
	// The collection first: there is nothing left to mount.
	second := w.pushBlob("developer", "acme/a", "collected first")
	w.later(26 * time.Hour)
	if got := mount(second); got != http.StatusAccepted {
		t.Errorf("a mount of a marked blob: %d", got)
	}
	w.later(26 * time.Hour)
	if got := mount(second); got != http.StatusAccepted || pull(second) != http.StatusNotFound || pull(first) != http.StatusOK {
		t.Errorf("after the collection: a mount %d, the first %d, the second %d", got, pull(first), pull(second))
	}

	// Together: the run that marks the source's links runs beside the mounts.
	var digests []string
	for _, s := range []string{"r1", "r2", "r3", "r4", "r5", "r6"} {
		digests = append(digests, w.pushBlob("developer", "acme/a", s))
	}
	codes := make([]int, len(digests))
	var wg sync.WaitGroup
	for i, d := range digests {
		wg.Go(func() { codes[i] = mount(d) })
	}
	w.later(26 * time.Hour)
	wg.Wait()
	w.later(26 * time.Hour)
	for i, d := range digests {
		switch got := pull(d); codes[i] {
		case http.StatusCreated:
			// The new link is a day old at most when the clock moved after it, so it may be marked but is never taken from a push.
			w.pushBlob("developer", "acme/b", `{}`)
			w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/b/manifests/v2", image(`{}`, "r"+strconv.Itoa(i+1)), "Content-Type", manifestType), "name a mounted blob")
		case http.StatusAccepted:
			if got != http.StatusNotFound {
				t.Errorf("not mounted %d and then %d", i, got)
			}
		default:
			t.Errorf("mount %d: %d", i, codes[i])
		}
	}
}

// Pushes that are the first to name a repository, at the same time, make one.
func TestFirstPushesAtTheSameTime(t *testing.T) {
	w := newWorld(t)
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() { w.pushBlob("developer", "acme/new", "blob "+strconv.Itoa(i)) })
	}
	wg.Wait()
	if made := w.facts("registry.repository_created"); len(made) != 1 {
		t.Errorf("%d repositories made", len(made))
	}
}
