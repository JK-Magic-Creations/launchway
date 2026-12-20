package cli_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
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

// inDir opens the directory of a path of a test, which the test made, and says the name of the file in it.
func inDir(t *testing.T, path string) (*os.Root, string) {
	t.Helper()
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	return root, filepath.Base(path)
}

// fileText reads a file the test expects, and says whether it is there.
func fileText(t *testing.T, path string) (string, bool) {
	t.Helper()
	root, name := inDir(t, path)
	data, err := root.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data), true
}

// A command that gives a file writes it to a new file it was told of, which only its owner reads, and never over one that exists.
func TestACommandThatGivesAFileWritesItWhereItWasToldAndNowhereElse(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	a := &fileFake{content: "the file's bytes"}
	f.answer = a.serve
	w.login(f)
	out := filepath.Join(t.TempDir(), "dist.tar")
	if code, _, errOut := w.run("", "pipelines", "download-artifact", flightID, artifactID, "--out", out); code != 0 {
		t.Fatalf("the download: %d %s", code, errOut)
	}
	if got, there := fileText(t, out); !there || got != a.content {
		t.Fatalf("the file holds %q (there: %v)", got, there)
	}
	root, name := inDir(t, out)
	if info, err := root.Stat(name); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode: %v %v", info, err)
	}
	before := len(f.operations())
	if code, _, errOut := w.run("", "pipelines", "download-artifact", flightID, artifactID, "--out", out); code != 2 || !strings.Contains(errOut, "must not exist") || len(f.operations()) != before {
		t.Errorf("a file that exists: %d %q, %d requests", code, errOut, len(f.operations())-before)
	}
}

// A range is asked for with its flag, and said on standard error; standard output is for a dash.
func TestACommandThatGivesAFileTakesARangeAndWritesToStandardOutput(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	a := &fileFake{content: "the file's bytes"}
	f.answer = a.serve
	w.login(f)
	part := filepath.Join(t.TempDir(), "part.tar")
	code, _, errOut := w.run("", "pipelines", "download-artifact", flightID, artifactID, "--out", part, "--range", "bytes=0-3")
	if got, there := fileText(t, part); code != 0 || !there || got != "the " || !strings.Contains(errOut, "bytes 0-3/12") {
		t.Errorf("a range: %d %q %q", code, got, errOut)
	}
	if a.ranges[len(a.ranges)-1] != "bytes=0-3" {
		t.Errorf("the Range header sent: %q", a.ranges)
	}
	if code, got, _ := w.run("", "pipelines", "download-artifact", flightID, artifactID, "--out", "-"); code != 0 || got != a.content {
		t.Errorf("to standard output: %d %q", code, got)
	}
}

// A command that gives a file needs --out, and a command that gives none takes neither flag; nothing is sent for them.
func TestTheFlagsOfAFileAreRefusedWhereTheyDoNotGo(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	f.answer = (&fileFake{content: "x"}).serve
	w.login(f)
	out := filepath.Join(t.TempDir(), "x.tar")
	before := len(f.operations())
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"no --out":                          {[]string{"pipelines", "download-artifact", flightID, artifactID}, "--out"},
		"--out on a command with no file":   {[]string{"pipelines", "list-flight-artifacts", flightID, "--out", out}, "--out is for a command that gives a file"},
		"--in on a command that takes none": {[]string{"pipelines", "list-flight-artifacts", flightID, "--in", out}, "--in is for a command that takes a file"},
	} {
		if code, _, errOut := w.run("", c.args...); code != 2 || !strings.Contains(errOut, c.want) {
			t.Errorf("%s: %d %q", name, code, errOut)
		}
	}
	if len(f.operations()) != before {
		t.Errorf("%d requests were sent for commands that could not be run", len(f.operations())-before)
	}
}

// A refusal of the server, or an answer that ends before its length, leaves no file.
func TestACommandThatGivesAFileLeavesNoFileForAFailure(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	a := &fileFake{content: "the file's bytes", status: 404}
	f.answer = a.serve
	w.login(f)
	out := filepath.Join(t.TempDir(), "x.tar")
	if code, _, errOut := w.run("", "pipelines", "download-artifact", flightID, artifactID, "--out", out); code == 0 || !strings.Contains(errOut, "not_found") {
		t.Errorf("a refusal: %d %q", code, errOut)
	}
	if _, there := fileText(t, out); there {
		t.Error("a refused download left a file")
	}
	a.status, a.cut = 0, true
	if code, _, _ := w.run("", "pipelines", "download-artifact", flightID, artifactID, "--out", out); code == 0 {
		t.Error("an answer that ended before its length was taken as the whole file")
	}
	if _, there := fileText(t, out); there {
		t.Error("a short answer left a file")
	}
}

// seenOfAnUpload is what the fake server saw of the request that sent a file.
type seenOfAnUpload struct {
	mu                 sync.Mutex
	sum, media, method string
}

// fileServer is a server of the contract fixture of files, which keeps what the upload of a file looked like.
func fileServer(t *testing.T) (*fake, *world, *seenOfAnUpload) {
	t.Helper()
	doc, err := contract.Merge(coreFragment(t), thingsFragment(t), bytesFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	text, err := doc.JSON()
	if err != nil {
		t.Fatal(err)
	}
	f, w, got := newFake(t), newWorld(t), &seenOfAnUpload{}
	f.contract = text
	f.answer = func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/organizations/acme/whoami":
			rw.Header().Set("Content-Type", "application/json")
			if _, werr := rw.Write([]byte(`{"organization":{"id":"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b","slug":"acme"},"principal":"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"}`)); werr != nil {
				panic(werr)
			}
		case "/v1/organizations/acme/test-files/notes":
			got.mu.Lock()
			got.sum, got.media, got.method = r.Header.Get("X-Content-SHA256"), r.Header.Get("Content-Type"), r.Method
			got.mu.Unlock()
			rw.WriteHeader(http.StatusNoContent)
		default:
			http.Error(rw, "not here", http.StatusNotFound)
		}
	}
	w.login(f)
	return f, w, got
}

// writeIn makes a file for a test in a directory of its own.
func writeIn(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	root, base := inDir(t, path)
	if err := root.WriteFile(base, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A command that takes a file sends it whole with the SHA-256 the server checks it against.
func TestACommandThatTakesAFileSendsItWithItsDigest(t *testing.T) {
	f, w, got := fileServer(t)
	in := writeIn(t, "notes.txt", []byte("some bytes of a file\n"))
	if code, _, errOut := w.run("", "byte-tests", "put-test-file", "notes", "--in", in); code != 0 {
		t.Fatalf("the upload: %d %s", code, errOut)
	}
	sum := sha256.Sum256([]byte("some bytes of a file\n"))
	ops := f.operations()
	got.mu.Lock()
	defer got.mu.Unlock()
	if got.method != "PUT" || ops[len(ops)-1].body != "some bytes of a file\n" || got.sum != hex.EncodeToString(sum[:]) || got.media != "application/octet-stream" {
		t.Errorf("what the server saw: %+v", got)
	}
}

// A file that is too large, or that is not there, and a command with no --in, are refused before anything is sent.
func TestAFileThatCannotBeSentIsRefusedBeforeAnythingIsSent(t *testing.T) {
	f, w, _ := fileServer(t)
	big := writeIn(t, "big", make([]byte, 16<<20+1))
	before := len(f.operations())
	for name, args := range map[string][]string{
		"a file that is too large": {"byte-tests", "put-test-file", "notes", "--in", big},
		"a file that is not there": {"byte-tests", "put-test-file", "notes", "--in", filepath.Join(t.TempDir(), "missing")},
		"no --in":                  {"byte-tests", "put-test-file", "notes"},
	} {
		if code, _, errOut := w.run("", args...); code != 2 || errOut == "" {
			t.Errorf("%s: %d %q", name, code, errOut)
		}
	}
	if len(f.operations()) != before {
		t.Errorf("%d requests were sent for files that could not be sent", len(f.operations())-before)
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
	text, there := fileText(t, path)
	if !there {
		t.Fatalf("no file %s", path)
	}
	return contract.Fragment{Name: path, Data: []byte(text)}
}
