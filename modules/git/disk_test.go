package git_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

type nothingDisk struct{ calls int }

func (d *nothingDisk) Ensure(context.Context, uuid.UUID, uuid.UUID, string) error {
	d.calls++
	return nil
}
func (d *nothingDisk) Remove(context.Context, uuid.UUID, uuid.UUID) error { d.calls++; return nil }
func (d *nothingDisk) Exists(uuid.UUID, uuid.UUID) (bool, error)          { d.calls++; return true, nil }
func (d *nothingDisk) List(uuid.UUID, int) ([]uuid.UUID, error)           { d.calls++; return nil, nil }
func (d *nothingDisk) SweepRemoved(int) (bool, error)                     { d.calls++; return false, nil }
func (d *nothingDisk) RemoveOrganization(context.Context, uuid.UUID, int) (bool, error) {
	d.calls++
	return true, nil
}

// A link is not ready until it is given a disk, which it may be once; every call before that is refused so the job tries again.
func TestTheDiskLinkRefusesUntilItIsGivenADiskOnceOnly(t *testing.T) {
	link, org, repo := git.NewDiskLink(), uuid.New(), uuid.New()
	if err := link.Ensure(t.Context(), org, repo, "main"); !errors.Is(err, git.ErrDiskNotReady) {
		t.Errorf("ensure before: %v", err)
	}
	if err := link.Remove(t.Context(), org, repo); !errors.Is(err, git.ErrDiskNotReady) {
		t.Errorf("remove before: %v", err)
	}
	if _, err := link.RemoveOrganization(t.Context(), org, 1); !errors.Is(err, git.ErrDiskNotReady) {
		t.Errorf("erase before: %v", err)
	}
	if _, err := link.Exists(org, repo); !errors.Is(err, git.ErrDiskNotReady) {
		t.Errorf("exists before: %v", err)
	}
	if _, err := link.List(org, 1); !errors.Is(err, git.ErrDiskNotReady) {
		t.Errorf("list before: %v", err)
	}
	if _, err := link.SweepRemoved(1); !errors.Is(err, git.ErrDiskNotReady) {
		t.Errorf("sweep before: %v", err)
	}
	d := &nothingDisk{}
	if err := link.Set(d); err != nil {
		t.Fatal(err)
	}
	if err := link.Set(&nothingDisk{}); !errors.Is(err, git.ErrDiskSet) {
		t.Errorf("a second disk: %v", err)
	}
	if err := link.Ensure(t.Context(), org, repo, "main"); err != nil || d.calls != 1 {
		t.Errorf("ensure after: %v, %d calls", err, d.calls)
	}
}
