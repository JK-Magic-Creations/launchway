package git

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// hits is a server that keeps the paths it was asked for.
type hits struct {
	mu    sync.Mutex
	paths []string
}

func (h *hits) add(path string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.paths = append(h.paths, path)
}

func (h *hits) all() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.paths)
}

// A repository's .lfsconfig must not choose where the Station's own machine asks for the large files.
func TestLargeFilesAreAskedOfTheRepositorysOwnAddressWhateverItsConfigSays(t *testing.T) {
	var elsewhere, asked hits
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere.add(r.URL.Path)
		http.NotFound(w, r)
	}))
	t.Cleanup(other.Close)
	origin := newOrigin(t, map[string]string{
		".gitattributes": "*.bin filter=lfs diff=lfs merge=lfs -text\n",
		".lfsconfig":     "[lfs]\n\turl = " + other.URL + "/chosen\n[remote \"origin\"]\n\tlfsurl = " + other.URL + "/chosen\n",
		"big.bin":        "version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat("a", 64) + "\nsize 12\n",
	})
	ctx := t.Context()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.add(r.URL.Path)
		uploadPack(ctx, t, origin, w, r)
	}))
	t.Cleanup(server.Close)
	c := newClient(t, execRunner{}, nil)
	_, err := c.Clone(ctx, Source{URL: server.URL + "/v1/repos/app", Ref: "main", AllowHTTP: true}, filepath.Join(t.TempDir(), "ws"), Checkout{LargeFiles: true})
	if err == nil {
		t.Error("the large file that nobody has was fetched")
	}
	if got := elsewhere.all(); len(got) != 0 {
		t.Errorf("the address the repository chose was asked: %v", got)
	}
	if !slices.Contains(asked.all(), "/v1/repos/app.git/info/lfs/objects/batch") {
		t.Errorf("the repository's own address was not asked: %v", asked.all())
	}
}
