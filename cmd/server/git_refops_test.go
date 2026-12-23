package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// Branches and tags are made, renamed and removed through the API with the server's own Git: a client reads them back, a repeat
// is answered as done, the default branch is kept, and each move is on the trail as a push is.
func TestBranchesAndTagsAreMadeRenamedAndRemovedThroughTheServer(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	dir, head := w.local(t)
	p := &pushing{t: t, w: w, dir: dir, url: w.url("acme", "payments")}
	p.push("main")
	const repo = "/repositories/payments"
	want := func(method, path, body string, status int) map[string]any {
		t.Helper()
		got, answer := w.api(t, method, repo+path, body)
		if got != status {
			t.Errorf("%s %s %s: %d %v, want %d", method, path, body, got, answer, status)
		}
		return answer
	}
	refs := func() string { return w.must(t, dir, w.owner.Text, "ls-remote", p.url) }

	if made := want(http.MethodPut, "/branches", `{"name":"topic"}`, http.StatusCreated); made["commit"] != head {
		t.Errorf("the branch: %v", made)
	}
	want(http.MethodPut, "/branches", `{"name":"topic","from":"main"}`, http.StatusOK)
	want(http.MethodPut, "/branches/rename", `{"name":"topic","new_name":"feature"}`, http.StatusOK)
	if got := refs(); !strings.Contains(got, "refs/heads/feature") || strings.Contains(got, "refs/heads/topic") {
		t.Errorf("after the rename:\n%s", got)
	}
	want(http.MethodPut, "/branches/rename", `{"name":"main","new_name":"trunk"}`, http.StatusUnprocessableEntity)
	want(http.MethodDelete, "/branches?name=main", "", http.StatusUnprocessableEntity)
	if gone := want(http.MethodDelete, "/branches?name=feature", "", http.StatusOK); gone["was"] != head {
		t.Errorf("the deletion: %v", gone)
	}
	want(http.MethodDelete, "/branches?name=feature", "", http.StatusNotFound)

	want(http.MethodPut, "/tags", `{"name":"v1","message":"The first"}`, http.StatusCreated)
	want(http.MethodPut, "/tags", `{"name":"v2","from":"v1"}`, http.StatusCreated)
	want(http.MethodPut, "/tags", `{"name":"v2","from":"v1","message":"again"}`, http.StatusConflict)
	got := refs()
	if !strings.Contains(got, "refs/tags/v1^{}") || !strings.Contains(got, "refs/tags/v2") {
		t.Errorf("the tags:\n%s", got)
	}
	want(http.MethodPut, "/branches", `{"name":"refs/heads/x"}`, http.StatusUnprocessableEntity)
	w.auditEntries(t, string(gitmodule.KindPushRefUpdated), 7)
}

// The files of a ref are downloaded as a zip and as a tar.gz under a folder named for the repository and the ref, with their
// length, and a ref that is not there is refused.
func TestTheFilesOfARefAreDownloadedAsAZipAndATarGz(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	dir, _ := w.local(t)
	p := &pushing{t: t, w: w, dir: dir, url: w.url("acme", "payments")}
	p.push("main")
	p.add("a.txt", "one\n")
	p.push("main")
	get := func(query string) (int, string, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, w.base+"/v1/organizations/acme/git/repositories/payments/archive"+query, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+w.owner.Text)
		res, err := w.client.Do(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		raw, rerr := io.ReadAll(res.Body)
		if cerr := res.Body.Close(); rerr != nil || cerr != nil {
			t.Fatal(errors.Join(rerr, cerr))
		}
		return res.StatusCode, res.Header.Get("Content-Disposition"), raw
	}
	status, saved, raw := get("?ref=main")
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if status != http.StatusOK || !strings.Contains(saved, "payments-main.zip") || err != nil {
		t.Fatalf("the zip: %d %q %v", status, saved, err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	if !slices.Contains(names, "payments-main/a.txt") {
		t.Errorf("the files of the zip: %v", names)
	}
	status, saved, raw = get("?format=tar.gz")
	if status != http.StatusOK || !strings.Contains(saved, "payments-main.tar.gz") || !bytes.HasPrefix(raw, []byte{0x1f, 0x8b}) {
		t.Errorf("the tar.gz: %d %q %d bytes", status, saved, len(raw))
	}
	if status, _, raw = get("?ref=nothing"); status != http.StatusNotFound {
		t.Errorf("a ref that is not there: %d %s", status, raw)
	}
}

// A file that is not text is committed through the API by its bytes, and a clone holds exactly those bytes.
func TestAFileThatIsNotTextIsCommittedByItsBytes(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	content := []byte{0, 0xff, 0xfe, 'P', 'N', 'G', 0}
	encoded := base64.StdEncoding.EncodeToString(content)
	commit := func(change string) (int, map[string]any) {
		return w.api(t, http.MethodPut, commitsOf, `{"branch":"main","title":"Add a picture","changes":[`+change+`]}`)
	}
	for _, refused := range []string{
		`{"action":"add","path":"a.png","text":"a","content_base64":"` + encoded + `"}`,
		`{"action":"add","path":"a.png","content_base64":"not base64"}`,
	} {
		if status, body := commit(refused); status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %v", refused, status, body)
		}
	}
	if status, body := commit(`{"action":"add","path":"a.png","content_base64":"` + encoded + `"}`); status != http.StatusCreated {
		t.Fatalf("the commit: %d %v", status, body)
	}
	dir := t.TempDir()
	w.must(t, dir, w.owner.Text, "clone", "-q", w.url("acme", "payments"), "copy")
	root, err := os.OpenRoot(filepath.Join(dir, "copy"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	got, err := root.ReadFile("a.png")
	if err != nil || !bytes.Equal(got, content) {
		t.Errorf("the bytes in a clone: %v %v", got, err)
	}
}
