package main

import (
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// A server with no disk that is told where the Git role is answers the same as the role does: it makes a repository, commits files to
// it and reads every part of it. With the role gone it says so, in words that ask to try again, and goes on answering everything else.
func TestAServerWithoutTheDiskAnswersThroughTheGitRole(t *testing.T) {
	peers := freeAddress(t)
	w := newGitTokenWorldWith(t, publicGitURL, "-git-peer-listen", peers)
	other := w.ordinaryServer(t, wiring{}, io.Discard, "-git-role-address", peers)
	roleBase, roleClient := w.base, w.client
	through := func() { w.base, w.client = other.base, other.client }
	direct := func() { w.base, w.client = roleBase, roleClient }

	through()
	dir, err := w.newRepository(t.Context(), w.owner.Text, "payments")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = untilThere(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	status, first := w.api(t, http.MethodPut, commitsOf, `{"branch":"main","title":"Begin","changes":[{"action":"add","path":"src/a.txt","text":"one\n"},{"action":"add","path":"b.txt","text":"b\n"}]}`)
	if status != http.StatusCreated {
		t.Fatalf("the first commit: %d %v", status, first)
	}
	root := text(first["commit"])
	tip := w.commitWithPull(t, root)

	reads := []string{
		"/repositories/payments/refs", "/repositories/payments/commits?rev=topic", "/repositories/payments/commits/" + tip,
		"/repositories/payments/tree?rev=topic&path=src", "/repositories/payments/blob?rev=topic&path=src/a.txt",
		"/repositories/payments/compare?base=main&head=topic", "/repositories/payments/blame?rev=topic&path=src/a.txt",
		"/repositories/payments/refs/nothing", "/repositories/payments/blob?rev=topic&path=nothing", "/repositories/payments/blob?rev=nothing&path=b.txt",
		"/repositories/payments/blob?rev=topic&path=../b",
	}
	for _, path := range reads {
		through()
		gotStatus, got := w.api(t, http.MethodGet, path, "")
		direct()
		wantStatus, want := w.api(t, http.MethodGet, path, "")
		delete(got, "request_id")
		delete(want, "request_id")
		if gotStatus != wantStatus || !reflect.DeepEqual(got, want) {
			t.Errorf("%s through the other server: %d %v\nfrom the Git role: %d %v", path, gotStatus, got, wantStatus, want)
		}
	}

	w.r.stop()
	w.r.done <- <-w.r.done // the world's cleanup waits for it too
	through()
	status, body := w.api(t, http.MethodGet, "/repositories/payments/refs", "")
	if status != http.StatusServiceUnavailable || !strings.Contains(text(body["detail"]), "cannot be reached") {
		t.Errorf("a read with the Git role gone: %d %v", status, body)
	}
	if status, body = w.api(t, http.MethodGet, "/repositories", ""); status != http.StatusOK {
		t.Errorf("the list with the Git role gone: %d %v", status, body)
	}
}
