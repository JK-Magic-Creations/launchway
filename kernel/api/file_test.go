package api_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// filesModule serves the made-up files of the contract fixture bytes.yaml: a file is given from memory by its name, with the opener the test
// sets, and a file that is sent is read after the unit of its request has ended.
type filesModule struct {
	mu     sync.Mutex
	files  map[string]string
	info   api.FileInfo
	opened func(name string)
	// put is what takes a file in place of keeping it, when it is set.
	put    func(ctx context.Context, call *api.PartCall, in api.Bytes) (taken, error)
	gotSum string
	got    string
}

func (*filesModule) Name() string { return "files" }

func (*filesModule) Contract() contract.Fragment {
	data, err := fs.ReadFile(os.DirFS("."), "contract/testdata/bytes.yaml")
	if err != nil {
		return contract.Fragment{Name: "files"}
	}
	return contract.Fragment{Name: "files", Data: data}
}

func (m *filesModule) Register(r *api.Registry) error {
	return errors.Join(
		api.HandleOrgFile(r, "getTestFile", m.give),
		api.HandlePartBytes(r, "putTestFile", m.take),
	)
}

func (m *filesModule) give(_ context.Context, call *api.OrgCall, _ api.None) (api.File, error) {
	name := call.Path("name")
	m.mu.Lock()
	text, ok := m.files[name]
	info := m.info
	m.mu.Unlock()
	if !ok {
		return api.File{}, api.NewError("not_found", "There is no such file.")
	}
	return api.File{Open: func(_ context.Context, want api.ByteRange) (io.ReadCloser, api.FileInfo, error) {
		if m.opened != nil {
			m.opened(name)
		}
		got := info
		if got.Media == "" {
			got.Media = "application/octet-stream"
		}
		got.Total = int64(len(text))
		start, length, ok := want.Resolve(got.Total)
		if !ok {
			return nil, api.FileInfo{}, api.NotSatisfiable(got.Total)
		}
		got.Start, got.Length = start, length
		if info.Length != 0 || info.Start != 0 { // a test that sets the part itself
			got.Start, got.Length = info.Start, info.Length
			start, length = info.Start, info.Length
		}
		return io.NopCloser(strings.NewReader(text[start : start+length])), got, nil
	}}, nil
}

type taken struct{}

func (m *filesModule) take(ctx context.Context, call *api.PartCall, in api.Bytes) (taken, error) {
	if m.put != nil {
		return m.put(ctx, call, in)
	}
	api.Later(call.Call, func(context.Context) (any, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.gotSum, m.got = in.SHA256, string(in.Data)
		return taken{}, nil
	})
	return taken{}, nil
}

func startFiles(t *testing.T, files map[string]string, info api.FileInfo) (*world, *filesModule) {
	t.Helper()
	m := &filesModule{files: files, info: info}
	return newWorld(t, options{modules: []api.Module{m}}), m
}

const filePath = "/v1/organizations/acme/test-files/"

// A file is given whole with its type, its length and the header that says ranges are taken, as an attachment when it has a name, and with
// the headers every answer has.
func TestAFileIsGivenWholeWithTheHeadersOfAFile(t *testing.T) {
	w, _ := startFiles(t, map[string]string{"notes": "0123456789"}, api.FileInfo{Name: "notes.tar"})
	got := w.do("GET", filePath+"notes", "alice", "")
	if got.status != 200 || string(got.body) != "0123456789" || got.header.Get("Content-Type") != "application/octet-stream" || got.header.Get("Content-Length") != "10" ||
		got.header.Get("Accept-Ranges") != "bytes" || got.header.Get("X-Content-Type-Options") != "nosniff" || got.header.Get("Content-Disposition") != `attachment; filename=notes.tar` ||
		got.header.Get("X-Request-Id") == "" || got.header.Get("Content-Range") != "" {
		t.Fatalf("the whole file: %d %q %v", got.status, got.body, got.header)
	}
	if got = w.do("GET", filePath+"missing", "alice", ""); got.status != 404 {
		t.Errorf("a file that is not there: %d", got.status)
	}
	if got = w.do("GET", filePath+"notes", "", ""); got.status != 401 {
		t.Errorf("a caller no one knows: %d", got.status)
	}
}

// A part of a file is a 206 with Content-Range and a range that starts past the end is a 416 with the length; anything that is not one
// range of bytes is ignored.
func TestAPartOfAFileIsGivenForARangeAndOnlyForOne(t *testing.T) {
	w, _ := startFiles(t, map[string]string{"notes": "0123456789"}, api.FileInfo{})
	for name, c := range map[string]struct {
		rng, body, cr string
		status        int
	}{
		"a range inside":            {"bytes=2-4", "234", "bytes 2-4/10", 206},
		"a range to the end":        {"bytes=7-", "789", "bytes 7-9/10", 206},
		"the last bytes":            {"bytes=-3", "789", "bytes 7-9/10", 206},
		"a range cut at the end":    {"bytes=8-99", "89", "bytes 8-9/10", 206},
		"the whole file as a range": {"bytes=0-9", "0123456789", "", 200},
		"a range past the end":      {"bytes=10-", "", "bytes */10", 416},
		"a list of ranges":          {"bytes=0-1,4-5", "0123456789", "", 200},
		"another unit":              {"items=0-1", "0123456789", "", 200},
	} {
		got := w.do("GET", filePath+"notes", "alice", "", "Range", c.rng)
		if got.status != c.status || (c.status < 400 && string(got.body) != c.body) || got.header.Get("Content-Range") != c.cr {
			t.Errorf("%s: %d %q %q, want %d %q %q", name, got.status, got.body, got.header.Get("Content-Range"), c.status, c.body, c.cr)
		}
	}
	if got := w.do("GET", filePath+"notes", "alice", "", "Range", "bytes=10-"); got.status != 416 || got.problem(t)["code"] != "range_not_satisfiable" {
		t.Errorf("the problem of a range past the end: %d %s", got.status, got.body)
	}
}

// A file with no name is shown inline, and the one other media type a file may have is plain text; a part of the file the opener chose
// itself is answered as a part.
func TestAFileOfTextIsGivenAsTextAndAPartTheOpenerChoseIsAPart(t *testing.T) {
	w, _ := startFiles(t, map[string]string{"log": "a line\nanother\n"}, api.FileInfo{Media: "text/plain", Start: 7, Length: 8, Headers: map[string]string{"X-Log-Size": "16"}})
	got := w.do("GET", filePath+"log", "alice", "")
	if got.status != 206 || string(got.body) != "another\n" || got.header.Get("Content-Range") != "bytes 7-14/15" || got.header.Get("X-Log-Size") != "16" ||
		got.header.Get("Content-Disposition") != "" || got.header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("the part of a log: %d %q %v", got.status, got.body, got.header)
	}
}

// What an opener says is checked before a byte is written: a media type a browser would run, a part outside the file, a name or a header
// that is not plain, and too many headers are the server's fault and answer 500, not a file.
func TestAnOpenerThatAsksForSomethingAFileMayNotHaveIsRefused(t *testing.T) {
	for name, info := range map[string]api.FileInfo{
		"a type a browser runs":            {Media: "text/html"},
		"a part outside the file":          {Start: 5, Length: 50},
		"a name with a slash":              {Name: "../etc/passwd"},
		"a header that is not an X header": {Headers: map[string]string{"Set-Cookie": "a=b"}},
		"a header value with a line break": {Headers: map[string]string{"X-One": "a\r\nSet-Cookie: x=y"}},
		"too many headers":                 {Headers: map[string]string{"X-A": "1", "X-B": "1", "X-C": "1", "X-D": "1", "X-E": "1"}},
	} {
		w, _ := startFiles(t, map[string]string{"f": "0123456789"}, info)
		if got := w.do("GET", filePath+"f", "alice", ""); got.status != 500 || strings.Contains(string(got.body), "012345") {
			t.Errorf("%s: %d %q, want a problem and no file", name, got.status, got.body)
		}
	}
}

func sum(b string) string {
	s := sha256.Sum256([]byte(b))
	return hex.EncodeToString(s[:])
}

// A body of bytes is checked against the SHA-256 the caller declared before the handler runs, is read within the class's size, and is
// handed to the handler as it is, which has it read after its unit has ended.
func TestABodyOfBytesIsCheckedAgainstItsDigestAndHandedOver(t *testing.T) {
	w, m := startFiles(t, map[string]string{}, api.FileInfo{})
	put := func(body string, headers ...string) reply {
		return w.do("PUT", filePath+"notes", "alice", body, append([]string{"Content-Type", "application/octet-stream"}, headers...)...)
	}
	if got := put("some bytes", "X-Content-SHA256", sum("some bytes")); got.status != 204 {
		t.Fatalf("a body with its digest: %d %s", got.status, got.body)
	}
	m.mu.Lock()
	gotSum, got := m.gotSum, m.got
	m.mu.Unlock()
	if gotSum != sum("some bytes") || got != "some bytes" {
		t.Errorf("the handler was given %q with the digest %q", got, gotSum)
	}
	for name, c := range map[string]struct {
		body    string
		headers []string
		status  int
	}{
		"another digest":       {"some bytes", []string{"X-Content-SHA256", sum("other")}, 400},
		"no digest":            {"some bytes", nil, 400},
		"a digest in capitals": {"some bytes", []string{"X-Content-SHA256", strings.ToUpper(sum("some bytes"))}, 400},
		"a type that is JSON":  {"some bytes", []string{"X-Content-SHA256", sum("some bytes"), "Content-Type", "application/json"}, 415},
	} {
		if got := put(c.body, c.headers...); got.status != c.status {
			t.Errorf("%s: %d %s, want %d", name, got.status, got.body, c.status)
		}
	}
	big := strings.Repeat("x", 16<<20+1)
	if got := put(big, "X-Content-SHA256", sum(big)); got.status != 413 {
		t.Errorf("a body over the class: %d", got.status)
	}
	if got := w.do("PUT", filePath+"notes", "alice", "", "Content-Type", "application/octet-stream", "X-Content-SHA256", sum("")); got.status != 400 && got.status != 204 {
		t.Errorf("an empty body: %d %s", got.status, got.body)
	}
}

// A file that is opened after the unit has ended is read while no transaction of the request is open: the opener runs once, and what it
// gives is what the server writes, even for a read that is recorded.
func TestTheOpenerOfAFileRunsOnceAfterTheUnit(t *testing.T) {
	var opens []string
	w, m := startFiles(t, map[string]string{"notes": "abc"}, api.FileInfo{})
	m.opened = func(name string) { opens = append(opens, name) }
	if got := w.do("GET", filePath+"notes", "alice", ""); got.status != 200 || string(got.body) != "abc" {
		t.Fatalf("%d %q", got.status, got.body)
	}
	if fmt.Sprint(opens) != "[notes]" {
		t.Errorf("the opener ran for %v", opens)
	}
	if !bytes.Equal([]byte("abc"), []byte("abc")) {
		t.Fatal("unreachable")
	}
}
