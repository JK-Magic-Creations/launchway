package cli_test

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

// preparing answers a creation whose storage is not there yet, and every read of it until ready says it is.
func preparing(f *fake, readyAfter int32) *atomic.Int32 {
	reads := &atomic.Int32{}
	at := "/v1/organizations/acme/git/repositories/billing"
	f.answer = func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			w.Header().Set("Location", at)
			f.reply(w, http.StatusCreated, `{"id":"2","name":"billing","storage":"preparing"}`)
		case r.URL.Path == at && reads.Add(1) >= readyAfter:
			f.reply(w, http.StatusOK, `{"id":"2","name":"billing","storage":"ready"}`)
		default:
			f.problem(w, http.StatusServiceUnavailable, "unavailable", "Try again")
		}
	}
	return reads
}

func TestACreationWaitsForWhatItMadeAndNoWaitDoesNot(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	reads := preparing(f, 3)
	code, out, errOut := w.run("", "git", "create-repository", "--yes", "--name", "billing", "--output", "json")
	if code != 0 || !strings.Contains(out, `"ready"`) || reads.Load() != 3 || !strings.Contains(errOut, "--no-wait") {
		t.Fatalf("waiting: %d %q %q after %d reads", code, out, errOut, reads.Load())
	}
	reads = preparing(f, 1)
	code, out, _ = w.run("", "git", "create-repository", "--yes", "--no-wait", "--name", "billing", "--output", "json")
	if code != 0 || !strings.Contains(out, `"preparing"`) || reads.Load() != 0 {
		t.Fatalf("not waiting: %d %q after %d reads", code, out, reads.Load())
	}
	code, out, _ = w.run("", "git", "create-repository", "--help")
	if code != 0 || !strings.Contains(out, "--no-wait") {
		t.Errorf("the help does not say that it waits: %d %q", code, out)
	}
}
