package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// ociManifest is the media type of an image manifest.
const ociManifest = "application/vnd.oci.image.manifest.v1+json"

// The server as it is composed serves images on /v2/ to access tokens, each doing what its role allows and no more, and shows an
// Organization nothing of another.
func TestAnImageIsPushedAndPulledThroughTheServerWithAccessTokens(t *testing.T) {
	w := newGitTokenWorld(t)
	developer := w.mint(t, w.acme, "developer")
	call := registryCalls(t, w)
	layer, manifest := pushImage(t, call, developer.Text)
	digest := digestOfContent(manifest)

	call(w.viewer.Text, http.MethodGet, "/v2/", "", "", http.StatusOK)
	header, pulled := call(w.viewer.Text, http.MethodGet, "/v2/acme/team/app/manifests/v1", "", "", http.StatusOK)
	if pulled != manifest || header.Get("Docker-Content-Digest") != digest {
		t.Errorf("the manifest pulled: %s %s", header.Get("Docker-Content-Digest"), pulled)
	}
	if _, got := call(w.viewer.Text, http.MethodGet, "/v2/acme/team/app/blobs/"+digestOfContent(layer), "", "", http.StatusOK); got != layer {
		t.Errorf("the layer pulled: %q", got)
	}
	refusedAndHidden(t, w, call, []byte(manifest), digestOfContent(layer))
}

// The repositories of an Organization are listed, read and deleted by the operations of the contract: with a token to read, and in
// a browser with a fresh passkey to delete one, after which nothing shows it and what another mounted from it is still there.
func TestARepositoryOfImagesIsListedAndDeletedThroughTheAPI(t *testing.T) {
	w := newGitTokenWorld(t)
	developer := w.mint(t, w.acme, "developer")
	call := registryCalls(t, w)
	layer, manifest := pushImage(t, call, developer.Text)
	call(developer.Text, http.MethodPost, "/v2/acme/team/copy/blobs/uploads/?mount="+digestOfContent(layer)+"&from=acme/team/app", "", "", http.StatusCreated)

	const base = "/v1/organizations/acme/registry/repositories"
	_, listed := call(w.viewer.Text, http.MethodGet, base, "", "", http.StatusOK)
	var page struct{ Items []struct{ ID, Name string } }
	if err := json.Unmarshal([]byte(listed), &page); err != nil || len(page.Items) != 2 || page.Items[0].Name != "team/app" || page.Items[1].Name != "team/copy" {
		t.Fatalf("the repositories: %v %s", err, listed)
	}
	app := base + "/" + page.Items[0].ID
	call(w.viewer.Text, http.MethodGet, app, "", "", http.StatusOK)
	_, tags := call(w.viewer.Text, http.MethodGet, app+"/tags", "", "", http.StatusOK)
	_, manifests := call(w.viewer.Text, http.MethodGet, app+"/manifests", "", "", http.StatusOK)
	for _, answer := range []string{tags, manifests} {
		if !strings.Contains(answer, digestOfContent(manifest)) || !strings.Contains(answer, `"pushed_by":{"kind":`) || !strings.Contains(answer, `"total_size":`) {
			t.Errorf("what the repository holds: %s", answer)
		}
	}
	call(w.stranger.Text, http.MethodGet, app, "", "", http.StatusNotFound)
	call(developer.Text, http.MethodDelete, app+"/manifests/"+digestOfContent(manifest), "", "", http.StatusNotFound)
	call(w.owner.Text, http.MethodDelete, app+"/manifests/"+digestOfContent(manifest), "", "", http.StatusNoContent)

	remove := func(confirm string, want int) {
		t.Helper()
		w.session.stepUp(t, w.r)
		if status, body := w.r.browse(w.session.cookies, "POST", app+"/delete", map[string]string{"confirm": confirm}); status != want {
			t.Fatalf("delete the repository, confirmed with %q: %d %s, want %d", confirm, status, body, want)
		}
	}
	call(w.owner.Text, http.MethodPost, app+"/delete", "application/json", `{"confirm":"team/app"}`, http.StatusForbidden)
	remove("team/copy", http.StatusUnprocessableEntity)
	remove("team/app", http.StatusNoContent)
	call(w.viewer.Text, http.MethodGet, app, "", "", http.StatusNotFound)
	call(w.viewer.Text, http.MethodGet, "/v2/acme/team/app/manifests/v1", "", "", http.StatusNotFound)
	if _, got := call(w.viewer.Text, http.MethodGet, "/v2/acme/team/copy/blobs/"+digestOfContent(layer), "", "", http.StatusOK); got != layer {
		t.Errorf("the mounted blob after its source was deleted: %q", got)
	}
	// The name is free at once: the next push makes the repository anew, empty of what the old one held.
	call(developer.Text, http.MethodPost, "/v2/acme/team/app/blobs/uploads/", "", "", http.StatusAccepted)
	call(w.viewer.Text, http.MethodGet, "/v2/acme/team/app/manifests/v1", "", "", http.StatusNotFound)
}

func digestOfContent(content string) string {
	sum := sha256.Sum256([]byte(content))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// pushImage pushes a one-layer image to acme/team/app under the tag v1.
func pushImage(t *testing.T, call registryCall, token string) (layer, manifest string) {
	t.Helper()
	config := `{"architecture":"amd64","os":"linux"}`
	layer = "the bytes of a layer"
	for _, content := range []string{config, layer} {
		call(token, http.MethodPost, "/v2/acme/team/app/blobs/uploads/?digest="+digestOfContent(content), "application/octet-stream", content, http.StatusCreated)
	}
	body, err := json.Marshal(map[string]any{
		"schemaVersion": 2, "mediaType": ociManifest,
		"config": map[string]any{"mediaType": "application/vnd.oci.image.config.v1+json", "digest": digestOfContent(config), "size": len(config)},
		"layers": []map[string]any{{"mediaType": "application/vnd.oci.image.layer.v1.tar", "digest": digestOfContent(layer), "size": len(layer)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	call(token, http.MethodPut, "/v2/acme/team/app/manifests/v1", ociManifest, string(body), http.StatusCreated)
	return layer, string(body)
}

// registryCall sends one request to the server's registry, holds the answer to a status and gives its headers and body.
type registryCall func(token, method, path, contentType, body string, want int) (http.Header, string)

func registryCalls(t *testing.T, w *gitTokenWorld) registryCall {
	t.Helper()
	return func(token, method, path, contentType, body string, want int) (http.Header, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, w.base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res, err := w.client.Do(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if cerr := res.Body.Close(); cerr != nil {
				t.Error(cerr)
			}
		}()
		answer, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, res.StatusCode, answer, want)
		}
		return res.Header, string(answer)
	}
}

// refusedAndHidden is what each token may not do with the image, and what another Organization sees of it.
func refusedAndHidden(t *testing.T, w *gitTokenWorld, call registryCall, manifest []byte, layerDigest string) {
	t.Helper()
	developer := w.mint(t, w.acme, "developer")
	sum := sha256.Sum256(manifest)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	call(w.viewer.Text, http.MethodPost, "/v2/acme/team/app/blobs/uploads/", "", "", http.StatusForbidden)
	call(w.viewer.Text, http.MethodPut, "/v2/acme/team/app/manifests/v2", ociManifest, string(manifest), http.StatusForbidden)
	call(developer.Text, http.MethodDelete, "/v2/acme/team/app/manifests/"+digest, "", "", http.StatusForbidden)

	for _, path := range []string{"/v2/acme/team/app/manifests/v1", "/v2/acme/team/app/blobs/" + layerDigest, "/v2/acme/team/app/tags/list"} {
		_, hidden := call(w.stranger.Text, http.MethodGet, path, "", "", http.StatusNotFound)
		_, none := call(w.stranger.Text, http.MethodGet, strings.Replace(path, "acme", "nobody", 1), "", "", http.StatusNotFound)
		if fmt.Sprint(codeOf(t, hidden)) != fmt.Sprint(codeOf(t, none)) {
			t.Errorf("another Organization and one that is not there answer apart at %s: %s and %s", path, hidden, none)
		}
		call("", http.MethodGet, path, "", "", http.StatusUnauthorized)
	}
	call(w.stranger.Text, http.MethodPost, "/v2/beta/theft/blobs/uploads/?mount="+layerDigest+"&from=acme/team/app", "", "", http.StatusAccepted)
	call(w.stranger.Text, http.MethodGet, "/v2/beta/theft/blobs/"+layerDigest, "", "", http.StatusNotFound)

	call(w.owner.Text, http.MethodDelete, "/v2/acme/team/app/manifests/"+digest, "", "", http.StatusAccepted)
	call(w.viewer.Text, http.MethodGet, "/v2/acme/team/app/manifests/v1", "", "", http.StatusNotFound)
}

// codeOf is the code of the first error of an answer of the registry.
func codeOf(t *testing.T, answer string) string {
	t.Helper()
	var refused struct {
		Errors []struct{ Code string }
	}
	if err := json.Unmarshal([]byte(answer), &refused); err != nil || len(refused.Errors) == 0 {
		t.Fatalf("not an answer of the registry: %s", answer)
	}
	return refused.Errors[0].Code
}
