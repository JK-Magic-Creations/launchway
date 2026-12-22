package git

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// A disk job that finds the module has no disk is told to try again, never a nil dereference.
func TestADiskJobWithNoDiskTriesAgainInsteadOfFailingOnNil(t *testing.T) {
	h, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{wantPresent, wantAbsent} {
		payload := []byte(`{"repository":"` + uuid.NewString() + `","wanted":"` + wanted + `"}`)
		if _, err = h.diskSync(t.Context(), work.Ref{}, payload); !errors.Is(err, ErrDiskNotReady) {
			t.Errorf("%s with no disk: %v, want ErrDiskNotReady", wanted, err)
		}
	}
	if _, err = h.reconcile(t.Context(), work.Ref{}, []byte(`{}`)); !errors.Is(err, ErrDiskNotReady) {
		t.Errorf("reconcile with no disk: %v, want ErrDiskNotReady", err)
	}
}

// A module given no key service says so when it is asked to seal or open the description of a pull request, never a nil dereference, and writes
// or reads nothing.
func TestAModuleWithNoKeyServiceRefusesToSealOrOpenADescription(t *testing.T) {
	h, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.sealBody(t.Context(), nil, uuid.New(), "text"); err == nil {
		t.Error("a description was sealed with no key service")
	}
	if _, err = h.openBody(t.Context(), nil, gitdb.GitPullRequest{}); err == nil {
		t.Error("a description was opened with no key service")
	}
}

// A page asks for one row more than it shows, to know whether another follows, and a limit with no bound asks for all.
func TestAPageReadsOneRowMoreThanItShowsAndAnUnboundedLimitReadsAll(t *testing.T) {
	for limit, want := range map[int]int32{0: 1, 1: 2, 50: 51, -1: 2147483647, 2147483647: 2147483647} {
		if got := pageSize(limit); got != want {
			t.Errorf("a page of %d reads %d rows, want %d", limit, got, want)
		}
	}
}

// An owners answer with no owner at all lists none as an empty list, never as null.
func TestAnOwnersAnswerWithNoOwnerListsNoneAsAnEmptyList(t *testing.T) {
	if got := (pullOwners{}).body(); got.All == nil || len(got.All) != 0 || got.Problems == nil {
		t.Errorf("an answer with no owners: %+v", got)
	}
}
