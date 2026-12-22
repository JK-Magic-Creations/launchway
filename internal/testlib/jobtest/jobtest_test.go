package jobtest_test

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/jobtest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
)

// The key a job was given is read back from its options, whatever else they say, and a job with none has none.
func TestTheDeduplicationKeyOfTheOptionsOfAJobIsReadBack(t *testing.T) {
	if got := jobtest.DedupKeyOf(nil); got != "" {
		t.Errorf("the key of no options: %q", got)
	}
	if got := jobtest.DedupKeyOf([]jobs.Option{jobs.Priority(3), jobs.MaxAttempts(2)}); got != "" {
		t.Errorf("the key of options that name none: %q", got)
	}
	if got := jobtest.DedupKeyOf([]jobs.Option{jobs.Priority(3), jobs.DedupKey("a/b/1")}); got != "a/b/1" {
		t.Errorf("the key given: %q", got)
	}
}
