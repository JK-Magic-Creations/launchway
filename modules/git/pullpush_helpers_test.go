package git_test

import (
	"encoding/json"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

type atomicInt = atomic.Int32

// reverseRevisions turns the list of revisions in the payload of a read job around.
func reverseRevisions(t *testing.T, raw []byte) []byte {
	t.Helper()
	var task struct {
		Repository string            `json:"repository"`
		Revisions  []json.RawMessage `json:"revisions"`
	}
	if err := json.Unmarshal(raw, &task); err != nil {
		t.Fatal(err)
	}
	slices.Reverse(task.Revisions)
	out, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// gitEventClose is the event of closing a pull request.
const gitEventClose = pulls.EventClose
