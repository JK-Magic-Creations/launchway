package registry_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/modules/registry"
)

// The repositories are listed a page at a time, to whoever may read them, and nothing of them to another Organization.
func TestRepositoriesAreListedAPageAtATime(t *testing.T) {
	w := newWorld(t)
	w.pushImage("developer", "acme/team/app", "v1", `{"os":"linux"}`, "one layer")
	w.pushImage("developer", "acme/team/base", "v1", `{"os":"linux"}`, "another layer")

	status, answer := w.call("viewer", http.MethodGet, "?limit=1", "")
	var page registry.RepositoryPage
	if err := json.Unmarshal([]byte(answer), &page); status != http.StatusOK || err != nil || len(page.Items) != 1 || page.Items[0].Name != "team/app" || page.NextCursor == nil {
		t.Fatalf("the first page: %d %s", status, answer)
	}
	if status, answer = w.call("viewer", http.MethodGet, "?limit=1&cursor="+*page.NextCursor, ""); status != http.StatusOK || !strings.Contains(answer, `"team/base"`) || strings.Contains(answer, "next_cursor") {
		t.Errorf("the second page: %d %s", status, answer)
	}
	id := w.repositoryID("team/app")
	for _, path := range []string{"", "/" + id, "/" + id + "/tags", "/" + id + "/manifests"} {
		if status, answer = w.call("stranger", http.MethodGet, path, ""); status != http.StatusNotFound {
			t.Errorf("another Organization at %q: %d %s", path, status, answer)
		}
	}
}

// What a repository holds is listed: its tags and its manifests, with their sizes and who pushed each when.
func TestTheTagsAndManifestsOfARepositoryAreListed(t *testing.T) {
	w := newWorld(t)
	m := w.pushImage("developer", "acme/team/app", "v1", `{"os":"linux"}`, "one layer")
	id := w.repositoryID("team/app")

	var tags registry.TagPage
	status, answer := w.call("viewer", http.MethodGet, "/"+id+"/tags", "")
	if err := json.Unmarshal([]byte(answer), &tags); status != http.StatusOK || err != nil || len(tags.Items) != 1 {
		t.Fatalf("the tags: %d %s", status, answer)
	}
	want := registry.TagBody{Name: "v1", Digest: digestOf(m), MediaType: manifestType, Size: int64(len(m)), TotalSize: int64(len(`{"os":"linux"}`) + len("one layer")),
		PushedBy: registry.PrincipalBody{Kind: "person", ID: callers["developer"].id.String()}, PushedAt: tags.Items[0].PushedAt}
	if tags.Items[0] != want || want.PushedAt.IsZero() {
		t.Errorf("the tag: %+v, want %+v", tags.Items[0], want)
	}
	var manifests registry.ManifestPage
	status, answer = w.call("viewer", http.MethodGet, "/"+id+"/manifests", "")
	if err := json.Unmarshal([]byte(answer), &manifests); status != http.StatusOK || err != nil || len(manifests.Items) != 1 || manifests.Items[0].Digest != digestOf(m) || manifests.Items[0].PushedAt.IsZero() {
		t.Errorf("the manifests: %d %s", status, answer)
	}
}

// A manifest is deleted by whoever may delete, with the tags that name it.
func TestAManifestIsDeletedThroughTheAPI(t *testing.T) {
	w := newWorld(t)
	m := w.pushImage("developer", "acme/app", "v1", `{"os":"linux"}`, "a layer")
	path := "/" + w.repositoryID("app") + "/manifests/" + digestOf(m)
	if status, answer := w.call("developer", http.MethodDelete, path, ""); status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("a developer deletes: %d %s", status, answer)
	}
	if status, answer := w.call("maintainer", http.MethodDelete, path, ""); status != http.StatusNoContent {
		t.Fatalf("a maintainer deletes: %d %s", status, answer)
	}
	w.want(http.StatusNotFound, w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/v1", ""), "the tag of a deleted manifest")
	if status, answer := w.call("maintainer", http.MethodDelete, path, ""); status != http.StatusNotFound {
		t.Errorf("deleted again: %d %s", status, answer)
	}
	if deleted, untagged := w.facts("registry.manifest_deleted"), w.facts("registry.tag_deleted"); len(deleted) != 1 || len(untagged) != 1 {
		t.Errorf("the ledger: %v, %v", deleted, untagged)
	}
}

// A repository is deleted in one recorded act, confirmed with its name. Its storage is given back after the grace; what another
// repository mounted from it stays, and its name can be used again.
func TestADeletedRepositoryGivesItsStorageBackAndAMountStays(t *testing.T) {
	w := newWorld(t)
	m := w.pushImage("developer", "acme/app", "v1", `{"os":"linux"}`, "shared layer", "a layer of its own")
	w.want(http.StatusCreated, w.ask("developer", http.MethodPost, "/v2/acme/copy/blobs/uploads/?mount="+digestOf("shared layer")+"&from=acme/app", ""), "mount")
	w.pushBlob("developer", "acme/copy", `{"os":"linux","copy":true}`)
	kept := image(`{"os":"linux","copy":true}`, "shared layer")
	w.want(http.StatusCreated, w.ask("developer", http.MethodPut, "/v2/acme/copy/manifests/v1", kept, "Content-Type", manifestType), "push the copy")
	before := w.holders()
	path := "/" + w.repositoryID("app")

	if status, answer := w.call("owner", http.MethodPost, path+"/delete", `{"confirm":"copy"}`); status != http.StatusUnprocessableEntity {
		t.Errorf("confirmed with another name: %d %s", status, answer)
	}
	if status, answer := w.call("developer", http.MethodPost, path+"/delete", `{"confirm":"app"}`); status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("a developer deletes: %d %s", status, answer)
	}
	w.removeRepository("app")
	w.want(http.StatusNotFound, w.ask("viewer", http.MethodGet, "/v2/acme/app/manifests/"+digestOf(m), ""), "a manifest of a deleted repository")
	w.want(http.StatusNotFound, w.ask("viewer", http.MethodGet, "/v2/acme/app/blobs/"+digestOf("shared layer"), ""), "a blob of a deleted repository")
	if status, answer := w.call("viewer", http.MethodGet, path, ""); status != http.StatusNotFound {
		t.Errorf("a deleted repository: %d %s", status, answer)
	}
	if deleted := w.facts("registry.repository_deleted"); len(deleted) != 1 || deleted[0]["repository"] != "app" {
		t.Errorf("the ledger: %v", deleted)
	}

	w.later(25 * time.Hour)
	// The config, the layer of its own and the manifest are let go; the shared layer is held by the repository that mounted it.
	if after := w.holders(); before-after != 3 {
		t.Errorf("%d objects were held before and %d after, want 3 fewer", before, after)
	}
	if got := w.want(http.StatusOK, w.ask("viewer", http.MethodGet, "/v2/acme/copy/blobs/"+digestOf("shared layer"), ""), "the mounted blob"); got.Body.String() != "shared layer" {
		t.Errorf("the mounted blob: %q", got.Body.String())
	}
	w.pushImage("developer", "acme/app", "v1", `{"os":"linux"}`, "a layer of the new one")
}
