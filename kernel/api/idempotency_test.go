package api_test

import (
	"bytes"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

const keyHeader = "Idempotency-Key"

func TestAReplayedKeyReturnsTheFirstAnswerAndDoesTheWorkOnce(t *testing.T) {
	w := newWorld(t, options{})
	first := w.do("POST", thingsPath, "alice", `{"name":"once"}`, keyHeader, "key-0000001")
	second := w.do("POST", thingsPath, "alice", `{"name":"once"}`, keyHeader, "key-0000001")
	if first.status != 201 || second.status != 201 || string(first.body) != string(second.body) {
		t.Fatalf("first %d %s, second %d %s", first.status, first.body, second.status, second.body)
	}
	if second.header.Get("Idempotency-Replayed") != "true" || first.header.Get("Idempotency-Replayed") != "" {
		t.Errorf("replay markers: %q %q", first.header.Get("Idempotency-Replayed"), second.header.Get("Idempotency-Replayed"))
	}
	if second.header.Get("Location") != first.header.Get("Location") || second.header.Get("Location") == "" {
		t.Errorf("the Location of the replay: %q", second.header.Get("Location"))
	}
	if n := w.things.created.Load(); n != 1 {
		t.Errorf("the handler ran %d times", n)
	}
}

func TestTheSameKeyWithAnotherBodyOrAnotherRouteIsRefused(t *testing.T) {
	w := newWorld(t, options{})
	w.do("POST", thingsPath, "alice", `{"name":"one"}`, keyHeader, "key-0000002")
	other := w.do("POST", thingsPath, "alice", `{"name":"two"}`, keyHeader, "key-0000002")
	if other.status != 422 || other.code(t) != "idempotency_key_reuse" {
		t.Errorf("another body: %d %s", other.status, other.body)
	}
	elsewhere := w.do("POST", "/v1/organizations/acme/echo", "alice", `{"message":"one"}`, keyHeader, "key-0000002")
	if elsewhere.status != 422 || elsewhere.code(t) != "idempotency_key_reuse" {
		t.Errorf("another operation: %d %s", elsewhere.status, elsewhere.body)
	}
	if n := w.things.created.Load(); n != 1 {
		t.Errorf("the handler ran %d times", n)
	}
}

func TestAKeyBelongsToTheCallerAndTheOrganization(t *testing.T) {
	w := newWorld(t, options{})
	body := `{"name":"mine"}`
	a := w.do("POST", thingsPath, "alice", body, keyHeader, "key-0000003")
	b := w.do("POST", thingsPath, "bob", body, keyHeader, "key-0000003")
	c := w.do("POST", "/v1/organizations/globex/things", "bob", body, keyHeader, "key-0000003")
	if a.status != 201 || b.status != 201 || c.status != 201 || b.header.Get("Idempotency-Replayed") != "" || c.header.Get("Idempotency-Replayed") != "" {
		t.Errorf("the keys of another caller or Organization were shared: %d %d %d", a.status, b.status, c.status)
	}
	if n := w.things.created.Load(); n != 3 {
		t.Errorf("the handler ran %d times, want 3", n)
	}
}

func TestAFailedRequestLeavesTheKeyFree(t *testing.T) {
	w := newWorld(t, options{})
	failed := w.do("POST", thingsPath, "alice", `{"name":"fail"}`, keyHeader, "key-0000004")
	retry := w.do("POST", thingsPath, "alice", `{"name":"fixed"}`, keyHeader, "key-0000004")
	if failed.status != 422 || retry.status != 201 || retry.header.Get("Idempotency-Replayed") != "" {
		t.Errorf("failed %d, retry %d", failed.status, retry.status)
	}
}

func TestAKeyThatIsNotAKeyIsRefused(t *testing.T) {
	w := newWorld(t, options{})
	for _, key := range []string{"short", strings.Repeat("k", 129), "has space in it", "semi;colon;key"} {
		if got := w.do("POST", thingsPath, "alice", `{"name":"x"}`, keyHeader, key); got.status != 400 || got.code(t) != "invalid_request" {
			t.Errorf("key %q: %d %s", key, got.status, got.body)
		}
	}
}

func TestRequestsWithTheSameKeyAtTheSameTimeDoTheWorkOnce(t *testing.T) {
	w := newWorld(t, options{})
	const n = 8
	replies := make([]reply, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			replies[i] = w.do("POST", thingsPath, "alice", `{"name":"race"}`, keyHeader, "key-0000005")
		}()
	}
	wg.Wait()
	replayed := 0
	for _, r := range replies {
		if r.status != 201 || string(r.body) != string(replies[0].body) {
			t.Fatalf("an answer differs: %d %s", r.status, r.body)
		}
		if r.header.Get("Idempotency-Replayed") == "true" {
			replayed++
		}
	}
	if got := w.things.created.Load(); got != 1 || replayed != n-1 {
		t.Errorf("the handler ran %d times and %d answers were replays, want 1 and %d", got, replayed, n-1)
	}
}

func TestConflictingRequestsWithTheSameKeyAtTheSameTimeLetOneWin(t *testing.T) {
	w := newWorld(t, options{})
	const n = 6
	statuses := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := `{"name":"left"}`
			if i%2 == 1 {
				body = `{"name":"right"}`
			}
			statuses[i] = w.do("POST", thingsPath, "alice", body, keyHeader, "key-0000006").status
		}()
	}
	wg.Wait()
	created, refused := 0, 0
	for _, s := range statuses {
		switch s {
		case 201:
			created++
		case 422:
			refused++
		}
	}
	if w.things.created.Load() != 1 || created < 1 || created+refused != n {
		t.Errorf("handler ran %d times; statuses %v", w.things.created.Load(), statuses)
	}
}

// keyRequired is the things module with its create operation saying a key is required.
type keyRequired struct{ *things }

func (k keyRequired) Contract() contract.Fragment {
	f := k.things.Contract()
	f.Data = bytes.Replace(f.Data, []byte("x-launchway-idempotency: optional"), []byte("x-launchway-idempotency: required"), 1)
	return f
}

// An operation whose contract requires a key is refused without one, before its handler runs; with one, it runs.
func TestAnOperationThatRequiresAKeyIsRefusedWithoutOne(t *testing.T) {
	w := newWorld(t, options{tweak: func(w *world, cfg *api.Config) {
		cfg.Modules = []api.Module{relay{}, keyRequired{w.things}}
	}})
	without := w.do("POST", thingsPath, "alice", `{"name":"keyless"}`)
	if without.status != 400 || without.code(t) != "invalid_request" || w.things.created.Load() != 0 {
		t.Errorf("no key: %d %s, %d made", without.status, without.body, w.things.created.Load())
	}
	with := w.do("POST", thingsPath, "alice", `{"name":"keyed"}`, keyHeader, "key-0000009")
	if with.status != 201 || w.things.created.Load() != 1 {
		t.Errorf("a key: %d %s", with.status, with.body)
	}
}

// A handler may say what the retry record keeps in place of its answer (api.KeepAnswerAs): a retry is answered with it, as the answer.
// It is held to the response the contract declares, as the answer is, before it is stored: one that does not fit fails the request and
// stores nothing, so a retry runs the handler again.
func TestWhatAHandlerKeepsInPlaceOfItsAnswerIsAnsweredToARetryAndHeldToTheContract(t *testing.T) {
	w := newWorld(t, options{})
	first := w.do("POST", thingsPath, "alice", `{"name":"keep"}`, keyHeader, "key-0000011")
	retry := w.do("POST", thingsPath, "alice", `{"name":"keep"}`, keyHeader, "key-0000011")
	if first.status != 201 || !strings.Contains(string(first.body), `"keep"`) || retry.status != 201 || !strings.Contains(string(retry.body), `"kept-instead"`) || retry.header.Get("Idempotency-Replayed") != "true" {
		t.Fatalf("the first answer %d %s, the retry %d %s", first.status, first.body, retry.status, retry.body)
	}
	bad := w.do("POST", thingsPath, "alice", `{"name":"keepbad"}`, keyHeader, "key-0000012")
	again := w.do("POST", thingsPath, "alice", `{"name":"keepbad"}`, keyHeader, "key-0000012")
	if bad.status != 500 || again.status != 500 || again.header.Get("Idempotency-Replayed") != "" {
		t.Errorf("a replacement that does not fit the contract: %d %s, then %d %s: want a failure each time, nothing stored", bad.status, bad.body, again.status, again.body)
	}
}
