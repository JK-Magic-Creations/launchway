package cli_test

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

const (
	flightID   = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a90"
	artifactID = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4ab0"
	artifactAt = "/v1/organizations/acme/flights/" + flightID + "/artifacts/" + artifactID
)

// fileFake answers the download of an artifact: the file it has, a part of it when asked for one, and what the test says for any other path.
type fileFake struct {
	mu      sync.Mutex
	ranges  []string
	content string
	status  int
	cut     bool
}

func (a *fileFake) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.URL.Path == "/v1/organizations/acme/whoami" {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"organization":{"id":"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b","slug":"acme"},"principal":"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"}`)); err != nil {
			panic(err)
		}
		return
	}
	if r.URL.Path != artifactAt {
		http.Error(w, "not here", http.StatusNotFound)
		return
	}
	a.ranges = append(a.ranges, r.Header.Get("Range"))
	if a.status != 0 {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(a.status)
		if _, err := w.Write([]byte(`{"type":"about:blank","title":"Not found","status":404,"code":"not_found","detail":"no","request_id":"req-1"}`)); err != nil {
			panic(err)
		}
		return
	}
	body := a.content
	w.Header().Set("Content-Type", "application/octet-stream")
	if a.cut {
		w.Header().Set("Content-Length", "100")
		body = a.content[:3]
	}
	if r.Header.Get("Range") == "bytes=0-3" {
		w.Header().Set("Content-Range", "bytes 0-3/12")
		w.WriteHeader(http.StatusPartialContent)
		body = a.content[:4]
	}
	if _, err := w.Write([]byte(body)); err != nil {
		return
	}
}

// A command that gives a file writes it to a new file it was told of, or to standard output, a range of it when asked for one, and never
// leaves a short or an unwanted file behind.
func TestACommandThatGivesAFileWritesItWhereItWasToldAndNowhereElse(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	a := &fileFake{content: "the file's bytes"}
	f.answer = a.serve
	w.login(f)
	dir := t.TempDir()
	out := filepath.Join(dir, "dist.tar")
	if code, _, errOut := w.run("", "pipelines", "download-artifact", flightID, artifactID, "--out", out); code != 0 {
		t.Fatalf("the download: %d %s", code, errOut)
	}
	if got, err := os.ReadFile(out); err != nil || string(got) != a.content {
		t.Fatalf("the file holds %q, %v", got, err)
	}
	if info, err := os.Stat(out); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode: %v %v", info, err)
	}
	// A file that exists is not written over, and nothing is sent for it.
	before := len(f.operations())
	if code, _, errOut := w.run("", "pipelines", "download-artifact", flightID, artifactID, "--out", out); code != 2 || !strings.Contains(errOut, "must not exist") || len(f.operations()) != before {
		t.Errorf("a file that exists: %d %q, %d requests", code, errOut, len(f.operations())-before)
	}
	// A range is asked for with its flag, and said on standard error.
	part := filepath.Join(dir, "part.tar")
	code, _, errOut := w.run("", "pipelines", "download-artifact", flightID, artifactID, "--out", part, "--range", "bytes=0-3")
	if got, err := os.ReadFile(part); code != 0 || err != nil || string(got) != "the " || !strings.Contains(errOut, "bytes 0-3/12") {
		t.Errorf("a range: %d %q %q %v", code, got, errOut, err)
	}
	if a.ranges[len(a.ranges)-1] != "bytes=0-3" {
		t.Errorf("the Range header sent: %q", a.ranges)
	}
	// Standard output is for a dash.
	if code, got, _ := w.run("", "pipelines", "download-artifact", flightID, artifactID, "--out", "-"); code != 0 || got != a.content {
		t.Errorf("to standard output: %d %q", code, got)
	}
}

// The refusals leave nothing: a command that gives a file needs --out, the other commands take neither flag, a refusal of the server leaves
// no file, and an answer that ends before its length leaves no short file.
func TestACommandThatGivesAFileLeavesNoFileForAFailure(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	a := &fileFake{content: "the file's bytes"}
	f.answer = a.serve
	w.login(f)
	dir := t.TempDir()
	out := filepath.Join(dir, "x.tar")
	if code, _, errOut := w.run("", "pipelines", "download-artifact", flightID, artifactID); code != 2 || !strings.Contains(errOut, "--out") {
		t.Errorf("no --out: %d %q", code, errOut)
	}
	if code, _, errOut := w.run("", "pipelines", "list-flight-artifacts", flightID, "--out", out); code != 2 || !strings.Contains(errOut, "--out is for a command that gives a file") {
		t.Errorf("--out on a command that gives none: %d %q", code, errOut)
	}
	if code, _, errOut := w.run("", "pipelines", "list-flight-artifacts", flightID, "--in", out); code != 2 || !strings.Contains(errOut, "--in is for a command that takes a file") {
		t.Errorf("--in on a command that takes none: %d %q", code, errOut)
	}
	a.status = 404
	if code, _, errOut := w.run("", "pipelines", "download-artifact", flightID, artifactID, "--out", out); code != 3 && code != 1 || !strings.Contains(errOut, "not_found") {
		t.Errorf("a refusal: %d %q", code, errOut)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("a refused download left a file: %v", err)
	}
	a.status, a.cut = 0, true
	if code, _, _ := w.run("", "pipelines", "download-artifact", flightID, artifactID, "--out", out); code == 0 {
		t.Error("an answer that ended before its length was taken as the whole file")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("a short answer left a file: %v", err)
	}
}

// A command that takes a file sends it whole with the SHA-256 the server checks it against, and refuses a file that is too large before
// anything is sent.
func TestACommandThatTakesAFileSendsItWithItsDigest(t *testing.T) {
	doc, err := contract.Merge(coreFragment(t), thingsFragment(t), bytesFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	text, err := doc.JSON()
	if err != nil {
		t.Fatal(err)
	}
	f, w := newFake(t), newWorld(t)
	f.contract = text
	var mu sync.Mutex
	var got struct{ sum, media, body, method string }
	f.answer = func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/organizations/acme/whoami" {
			rw.Header().Set("Content-Type", "application/json")
			if _, err := rw.Write([]byte(`{"organization":{"id":"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b","slug":"acme"},"principal":"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"}`)); err != nil {
				panic(err)
			}
			return
		}
		if r.URL.Path != "/v1/organizations/acme/test-files/notes" {
			http.Error(rw, "not here", http.StatusNotFound)
			return
		}
		raw := make([]byte, 1<<20)
		n, _ := r.Body.Read(raw)
		mu.Lock()
		got.sum, got.media, got.body, got.method = r.Header.Get("X-Content-SHA256"), r.Header.Get("Content-Type"), string(raw[:n]), r.Method
		mu.Unlock()
		rw.WriteHeader(http.StatusNoContent)
	}
	w.login(f)
	in := filepath.Join(t.TempDir(), "notes.txt")
	if err = os.WriteFile(in, []byte("some bytes of a file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := w.run("", "byte-tests", "put-test-file", "notes", "--in", in); code != 0 {
		t.Fatalf("the upload: %d %s", code, errOut)
	}
	sum := sha256.Sum256([]byte("some bytes of a file\n"))
	mu.Lock()
	defer mu.Unlock()
	if got.method != "PUT" || got.body != "some bytes of a file\n" || got.sum != hex.EncodeToString(sum[:]) || got.media != "application/octet-stream" {
		t.Errorf("what the server saw: %+v", got)
	}
	big := filepath.Join(t.TempDir(), "big")
	if err = os.WriteFile(big, make([]byte, 16<<20+1), 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(f.operations())
	if code, _, errOut := w.run("", "byte-tests", "put-test-file", "notes", "--in", big); code != 2 || !strings.Contains(errOut, "cannot be read") || len(f.operations()) != before {
		t.Errorf("a file that is too large: %d %q", code, errOut)
	}
	if code, _, errOut := w.run("", "byte-tests", "put-test-file", "notes"); code != 2 || !strings.Contains(errOut, "--in") {
		t.Errorf("no --in: %d %q", code, errOut)
	}
}

func coreFragment(t *testing.T) contract.Fragment { return fragmentOf(t, "../../core.yaml") }
func thingsFragment(t *testing.T) contract.Fragment {
	return fragmentOf(t, "../../contract/testdata/things.yaml")
}
func bytesFixture(t *testing.T) contract.Fragment {
	return fragmentOf(t, "../../contract/testdata/bytes.yaml")
}

func fragmentOf(t *testing.T, path string) contract.Fragment {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return contract.Fragment{Name: path, Data: data}
}
