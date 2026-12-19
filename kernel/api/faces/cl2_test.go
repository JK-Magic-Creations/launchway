package faces_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// usageIs says whether the error is a usage error of the kind, with what is expected.
func usageIs(err error, kind faces.UsageKind, expect string) bool {
	var ue *faces.UsageError
	return errors.As(err, &ue) && ue.Kind == kind && ue.Expect == expect
}

// The key and the ETag are the caller's own inputs: each goes out as its header when the operation takes it, and is refused when it does
// not, before anything is sent.
func TestTheKeyAndTheETagGoOutAsHeadersOrAreRefused(t *testing.T) {
	create := command(t, "gitCreateRepository")
	req, err := create.Request(faces.Input{Organization: "acme", Flags: map[string]string{"name": "x"}, IdempotencyKey: "my-key-0001"})
	if err != nil || req.Header.Get("Idempotency-Key") != "my-key-0001" {
		t.Fatalf("a key for an operation that takes one: %v %v", req.Header, err)
	}
	for _, bad := range []string{"a/b", "a\\b", "a\nb"} {
		if _, err = create.Request(faces.Input{Organization: "acme", Flags: map[string]string{"name": "x"}, IdempotencyKey: bad}); !usageIs(err, faces.UsageKey, "valid") {
			t.Errorf("the key %q was let through", bad)
		}
	}
	list := command(t, "gitListRepositories")
	if _, err = list.Request(faces.Input{Organization: "acme", IdempotencyKey: "my-key-0001"}); !usageIs(err, faces.UsageKey, "none") {
		t.Errorf("a key for a read: %v", err)
	}
}

// An ETag goes out as If-Match where the operation is an update, is required there, and is refused where there is nothing to match; the
// read that gets one is the same address.
func TestAnETagIsRequiredForAnUpdateAndRefusedForARead(t *testing.T) {
	list := command(t, "gitListRepositories")
	if _, err := list.Request(faces.Input{Organization: "acme", IfMatch: `"v1"`}); !usageIs(err, faces.UsageETag, "none") {
		t.Errorf("an ETag for a read: %v", err)
	}
	update := command(t, "gitUpdateRepository")
	_, err := update.Request(faces.Input{Organization: "acme", Args: []string{"r1"}, Flags: map[string]string{"archived": "true"}})
	if !usageIs(err, faces.UsageRequired, "") {
		t.Errorf("an update with no ETag: %v", err)
	}
	if _, err = update.Request(faces.Input{Organization: "acme", Args: []string{"r1"}, Flags: map[string]string{"archived": "true"}, IfMatch: "a\nb"}); !usageIs(err, faces.UsageETag, "valid") {
		t.Error("an ETag with a control character was let through")
	}
	read, err := update.ReadRequest(faces.Input{Organization: "acme", Args: []string{"r1"}})
	if err != nil || read.Method != "GET" || read.Path != "/v1/organizations/acme/git/repositories/r1" {
		t.Errorf("the read for the ETag: %+v %v", read, err)
	}
	if _, err = list.ReadRequest(faces.Input{Organization: "acme"}); err == nil {
		t.Error("a list has no one thing to read the ETag of")
	}
}

// A page is its items and the cursor of the next; many pages join into one answer without a cursor, and a list is written one item on
// a line with the control characters of an item escaped.
func TestPagesJoinAndLinesAreOneItemEach(t *testing.T) {
	items, next, err := faces.Page([]byte(`{"items":[{"a":1},{"a":2}],"next_cursor":"c2"}`))
	if err != nil || len(items) != 2 || next != "c2" {
		t.Fatalf("a page: %v %q %v", items, next, err)
	}
	joined, err := faces.Joined(append(items, json.RawMessage(`{"a":3}`)))
	if err != nil || string(joined) != `{"items":[{"a":1},{"a":2},{"a":3}]}` {
		t.Errorf("joined: %s %v", joined, err)
	}
	lines, err := faces.Lines([]json.RawMessage{json.RawMessage("{\"a\":\"x\u0085\"}"), json.RawMessage(`{"a": 2}`)})
	if err != nil || string(lines) != "{\"a\":\"x\\u0085\"}\n{\"a\":2}\n" {
		t.Errorf("lines: %q %v", lines, err)
	}
	if _, _, err = faces.Page([]byte(`{"items":3}`)); err == nil {
		t.Error("a body whose items are not a list is not a page")
	}
	if _, err = faces.Lines([]json.RawMessage{json.RawMessage(`{`)}); err == nil {
		t.Error("an item that is not JSON was written")
	}
}
