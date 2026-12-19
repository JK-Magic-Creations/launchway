package git_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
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

// importDisk is a disk that imports and says what it was asked.
type importDisk struct {
	nothingDisk
	org, repo uuid.UUID
	got       git.ImportRequest
}

func (d *importDisk) Import(_ context.Context, org, repo uuid.UUID, in git.ImportRequest) (git.ImportProof, error) {
	d.org, d.repo, d.got = org, repo, in
	return git.ImportProof{Refs: len(in.Refs), Compared: len(in.Refs)}, nil
}

// The link passes an import to a disk that imports, and says plainly when the disk does not or is not there yet.
func TestTheDiskLinkPassesAnImportToADiskThatImports(t *testing.T) {
	link, org, repo := git.NewDiskLink(), uuid.New(), uuid.New()
	req := git.ImportRequest{Refs: []git.ImportedRef{{Name: "refs/heads/main", ID: strings.Repeat("a", 40)}}}
	if _, err := link.Import(t.Context(), org, repo, req); !errors.Is(err, git.ErrDiskNotReady) {
		t.Errorf("import before a disk: %v", err)
	}
	if err := link.Set(&nothingDisk{}); err != nil {
		t.Fatal(err)
	}
	if _, err := link.Import(t.Context(), org, repo, req); !errors.Is(err, git.ErrImportUnsupported) {
		t.Errorf("import on a disk that does not import: %v", err)
	}
	other := git.NewDiskLink()
	d := &importDisk{}
	if err := other.Set(d); err != nil {
		t.Fatal(err)
	}
	proof, err := other.Import(t.Context(), org, repo, req)
	if err != nil || proof.Refs != 1 || d.org != org || d.repo != repo || len(d.got.Refs) != 1 {
		t.Errorf("import on a disk that imports: %+v %v, disk saw %v %v %+v", proof, err, d.org, d.repo, d.got)
	}
}

// The three steps of an import: the unit names the target, the disk writes it, the second unit records the proof. A repository that is
// not live, or not there, is not a target; a proof that left a ref uncompared is not recorded.
func TestAnImportIsTargetedThenWrittenThenRecorded(t *testing.T) {
	w := newWorld(t)
	d := &importDisk{}
	h, err := git.NewOnDisk(git.Config{}, d, &fakeQueue{})
	if err != nil {
		t.Fatal(err)
	}
	w.h = h
	repo := w.mustCreate(t, w.a, "moved")
	var tg git.ImportTarget
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		tg, err = w.h.ImportTarget(ctx, u, repo.ID)
		return err
	}); err != nil || tg.Repository != repo.ID || tg.DefaultBranch != repo.DefaultBranch || tg.Organization == uuid.Nil {
		t.Fatalf("the target: %+v %v", tg, err)
	}
	targetOf := func(id uuid.UUID) error {
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			_, e := w.h.ImportTarget(ctx, u, id)
			return e
		})
	}
	if err = targetOf(uuid.New()); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("a repository that is not there: %v, want ErrNotFound", err)
	}
	if _, err = w.trash(t, w.a, repo); err != nil {
		t.Fatal(err)
	}
	if err = targetOf(repo.ID); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("a repository in the trash: %v, want ErrNotFound", err)
	}
}

// The proof of an import is recorded once every ref was compared, and not before.
func TestAnImportIsWrittenThenItsProofRecorded(t *testing.T) {
	w := newWorld(t)
	d := &importDisk{}
	h, err := git.NewOnDisk(git.Config{}, d, &fakeQueue{})
	if err != nil {
		t.Fatal(err)
	}
	w.h = h
	var tg git.ImportTarget
	live := w.mustCreate(t, w.a, "live")
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		tg, err = w.h.ImportTarget(ctx, u, live.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	req := git.ImportRequest{Refs: []git.ImportedRef{{Name: "refs/heads/main", ID: strings.Repeat("b", 40)}}}
	proof, err := w.h.ImportToDisk(t.Context(), git.ImportTarget{Organization: tg.Organization, Repository: live.ID}, req)
	if err != nil || d.repo != live.ID || proof.Refs != 1 {
		t.Fatalf("the write: %+v %v", proof, err)
	}
	record := func(p git.ImportProof) error {
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.h.RecordImport(ctx, u, live.ID, p) })
	}
	if err = record(git.ImportProof{Refs: 3, Compared: 2}); !errors.Is(err, git.ErrImportUnproved) {
		t.Errorf("a proof with a ref uncompared: %v, want ErrImportUnproved", err)
	}
	if err = record(proof); err != nil {
		t.Fatal(err)
	}
	if f := w.facts(t); fmt.Sprint(f["refs"], f["compared"]) != "1 1" {
		t.Errorf("the entry: %v", f)
	}
	if k := w.kinds(); k[len(k)-1] != git.KindImported {
		t.Errorf("entries %v", k)
	}
}
