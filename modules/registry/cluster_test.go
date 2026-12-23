package registry_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// A cluster's nodes and a pipeline's steps all sign in with one secret, and a client moves several layers of an image at once:
// what they ask together is taken, neither too many at once nor too many in a row.
func TestSixClientsWithOneTokenPushAndPullThirtyLayers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	const clients, layers, together = 6, 30, 3
	// As many bodies under way at once as six clients send.
	w.holdUploads(clients * together)()
	// Each asks for a layer as a client does: is it there, send it, and later read it.
	one := func(method, path, body string, status int) {
		var rd io.Reader = strings.NewReader(body)
		if res := w.send("developer", method, path, rd); res.Code != status {
			t.Errorf("%s %s: %d %q, want %d", method, path, res.Code, res.Body.String(), status)
		}
	}
	var all sync.WaitGroup
	for c := range clients {
		for n := range together {
			all.Go(func() {
				for l := n; l < layers; l += together {
					content := fmt.Sprintf("layer %d of client %d", l, c)
					d := digestOf(content)
					one(http.MethodHead, "/v2/acme/app/blobs/"+d, "", http.StatusNotFound)
					one(http.MethodPost, "/v2/acme/app/blobs/uploads/?digest="+d, content, http.StatusCreated)
					one(http.MethodHead, "/v2/acme/app/blobs/"+d, "", http.StatusOK)
					one(http.MethodGet, "/v2/acme/app/blobs/"+d, "", http.StatusOK)
				}
			})
		}
	}
	all.Wait()
}
