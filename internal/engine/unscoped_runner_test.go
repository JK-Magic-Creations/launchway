package engine

import (
	"context"
	"errors"
	"github.com/jk-magic-creations/launchway/internal/testdb"
	"testing"
	"time"
)

// A Runner whose Organization is not known is refused by every call that hands out work, with the same explicit error, never
// answered as "no work" (which hides the mistake) and never served as some other Organization's.
func TestEveryTakeRefusesARunnerWithoutAnOrganization(t *testing.T) {
	e, err := Open(Options{Database: testdb.New(t), LeaseTTL: ttl, Now: newClock().Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	ctx := context.Background()
	r := RunnerInfo{ID: "r", Name: "no org", Targets: []string{"kind"}}
	targets := []string{"kind"}
	calls := map[string]func() error{
		"Lease":       func() error { _, err := e.Lease(ctx, r, 0); return err },
		"LeaseDeploy": func() error { _, err := e.LeaseDeploy(ctx, r, targets, 0); return err },
		"LeaseVerify": func() error { _, err := e.LeaseVerify(ctx, r, targets, 0); return err },
		"TakeCommand": func() error { _, err := e.TakeCommand(ctx, r, targets, time.Millisecond); return err },
		"TakeInspect": func() error { _, err := e.TakeInspect(ctx, r, targets, time.Millisecond); return err },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s with a Runner that has no Organization: %v, want ErrInvalid", name, err)
		}
	}
}
