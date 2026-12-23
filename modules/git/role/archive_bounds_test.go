package role

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// gitSaid runs Git on the repository on the disk with what is given on its input, and returns the one line it says.
func (hs *history) gitSaid(input string, args ...string) string {
	hs.t.Helper()
	path, err := hs.h.storage.path(hs.org, hs.repo)
	if err != nil {
		hs.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(hs.t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/true")
	cmd.Path, cmd.Args = hs.h.git, append([]string{hs.h.git, "--git-dir=" + path, "-c", "user.name=Ann", "-c", "user.email=ann@example.invalid"}, args...)
	cmd.Env, cmd.Stdin = testlib.Env(hs.work), strings.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		hs.t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// treeOf is a tree of n entries that all name one object, each name ending in long.
func (hs *history) treeOf(n int, mode, kind, id, long string) string {
	var in strings.Builder
	for i := range n {
		fmt.Fprintf(&in, "%s %s %s\te%05d%s\n", mode, kind, id, i, long)
	}
	return hs.gitSaid(in.String(), "mktree")
}

// A few trees that name each other make millions of files, or of folders, out of a handful of objects, and the bytes of the files
// bound neither: such a ref is refused by the number of what it holds, and what is read of it is not kept.
func TestARefOfMillionsOfFilesOrFoldersIsNotArchived(t *testing.T) {
	hs := newHistory(t)
	hs.commit("one", map[string]string{"a": "a\n"})
	hs.push()
	empty := hs.gitSaid("", "hash-object", "-w", "--stdin")
	nested := func(n int, mode, kind, id, long string, levels int) string {
		id = hs.treeOf(n, mode, kind, id, long)
		for range levels - 1 {
			id = hs.treeOf(n, "040000", "tree", id, long)
		}
		return id
	}
	files := nested(100, "100644", "blob", empty, "", 3)
	folders := nested(1000, "040000", "tree", hs.gitSaid("", "mktree"), "", 2)
	// Fewer entries than are refused by their number, under names of a thousand bytes.
	longNames := nested(40, "100644", "blob", empty, strings.Repeat("n", 1000), 3)
	for name, tree := range map[string]string{"files": files, "folders": folders, "long-names": longNames} {
		hs.gitSaid("", "update-ref", "refs/heads/"+name, hs.gitSaid("many\n", "commit-tree", tree))
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		_, _, err := hs.h.srv.Archive(t.Context(), hs.caller, gitview.ArchiveQuery{Rev: name, Format: "zip", Folder: "f"})
		runtime.ReadMemStats(&after)
		var refused *gitview.Refusal
		if !errors.Is(err, gitview.ErrTooLarge) || !errors.As(err, &refused) || !strings.Contains(refused.Detail, "files and folders") {
			t.Errorf("a ref of a million %s: %v", name, err)
		}
		// All that was allocated on the way, so more than was ever held at once.
		if made := (after.TotalAlloc - before.TotalAlloc) >> 20; made > 256 {
			t.Errorf("a ref of a million %s allocated %d MiB", name, made)
		} else {
			t.Logf("a ref of a million %s allocated %d MiB", name, made)
		}
	}
}

// The place in which a snapshot is made goes to the Organizations in the order in which they asked while it was taken, so that one
// that asks again at once does not keep it; a turn that is not asked for again lapses.
func TestTheMakingOfSnapshotsIsGivenInTurn(t *testing.T) {
	var places turns
	one, two, at := uuid.New(), uuid.New(), time.Unix(1_800_000_000, 0)
	take := func(what string, org uuid.UUID, want bool) func() {
		t.Helper()
		leave, ok := places.enter(org, at)
		if ok != want {
			t.Errorf("%s: %v, want %v", what, ok, want)
		}
		return leave
	}
	first := take("the place is free", one, true)
	take("another while it is taken", two, false)
	first()
	first()
	take("the first again while the other waits", one, false)
	second := take("the one that waited", two, true)
	take("the first while the other has it", one, false)
	second()
	take("the other again while the first waits", two, false)
	take("the first in its turn", one, true)()
	at = at.Add(turnKept + time.Second)
	take("a turn that was not asked for again lapses", one, true)()
}

// A commit too large to be answered with its pack leaves it with the repository: it is published from there, let go when the commit
// is not made, and one that is not held any more says to make the commit again.
func TestALargePreparedCommitIsHeldWhereTheRepositoryIs(t *testing.T) {
	hs := newHistory(t)
	first := hs.commit("one", map[string]string{"a": "a\n"})
	hs.push()
	large := gitview.Change{Action: gitview.ActionAdd, Path: "large", Binary: []byte(noise(3 << 20))}
	let := hs.prepare(written(first, large))
	if let.Held == "" || let.Pack != nil {
		t.Fatalf("a large commit: held %q, %d bytes of pack", let.Held, len(let.Pack))
	}
	let.Abandon = true
	if _, err := hs.h.srv.PublishWrite(t.Context(), hs.caller, let); err != nil {
		t.Fatal(err)
	}
	hs.nothingStaged()
	let.Abandon = false
	if _, err := hs.h.srv.PublishWrite(t.Context(), hs.caller, let); !errors.Is(err, gitview.ErrConflict) || !strings.Contains(saysOf(err), "make it again") {
		t.Errorf("a pack that is gone: %v", err)
	}
	made := hs.save(written(first, large))
	if tip := strings.TrimSpace(hs.bare("rev-parse", "main")); made.Held == "" || tip != made.Commit {
		t.Errorf("published from where it is held: main is %s, the commit %+v", tip, made.Commit)
	}
	hs.nothingStaged()
}
