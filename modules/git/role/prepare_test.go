package role

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

// Git may be prepared twice, when the decision ran out before it started. What the first preparation let it force says nothing of the second.
func TestGitThatIsPreparedAgainForgetsWhatItCouldForce(t *testing.T) {
	storage := newStorageWith(t)
	org, repo := newID(t), newID(t)
	if err := storage.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	path, err := storage.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	s, c, l := &Server{storage: storage}, &call{req: request{service: receivePack}}, &lease{path: path}
	var stderr bytes.Buffer
	c.denyForce = false
	if p := s.packProcess(c, l, "", 0, nil, strings.NewReader(""), io.Discard, &stderr); p.Path == "" || c.mayForce.Load() == nil {
		t.Fatalf("Git that may force is not known to: %+v", p)
	}
	c.denyForce = true
	s.packProcess(c, l, "", 0, nil, strings.NewReader(""), io.Discard, &stderr)
	if c.mayForce.Load() != nil {
		t.Error("Git was prepared to refuse a forced push, and is taken for one that may force")
	}
}
