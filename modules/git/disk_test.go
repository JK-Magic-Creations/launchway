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
func (d *nothingDisk) Head(uuid.UUID, uuid.UUID) (string, error)          { d.calls++; return "main", nil }
func (d *nothingDisk) SetHead(context.Context, uuid.UUID, uuid.UUID, string) error {
	d.calls++
	return nil
}
func (d *nothingDisk) List(uuid.UUID, int) ([]uuid.UUID, error) { d.calls++; return nil, nil }
func (d *nothingDisk) SweepRemoved(int) (bool, error)           { d.calls++; return false, nil }
func (d *nothingDisk) Maintain(context.Context, uuid.UUID, uuid.UUID) error {
	d.calls++
	return nil
}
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
	if _, err := link.Head(org, repo); !errors.Is(err, git.ErrDiskNotReady) {
		t.Errorf("head before: %v", err)
	}
	if err := link.SetHead(t.Context(), org, repo, "main"); !errors.Is(err, git.ErrDiskNotReady) {
		t.Errorf("set head before: %v", err)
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
	// short, when set, is a report that compared fewer refs than it has.
	short bool
}

func (d *importDisk) Import(_ context.Context, org, repo uuid.UUID, in git.ImportRequest) (git.ImportReport, error) {
	d.org, d.repo, d.got = org, repo, in
	if d.short {
		return git.ImportReport{Refs: len(in.Refs), Compared: len(in.Refs) - 1}, nil
	}
	return git.ImportReport{Refs: len(in.Refs), Compared: len(in.Refs)}, nil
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
	req := git.ImportRequest{Refs: []git.ImportedRef{{Name: "refs/heads/dev", ID: strings.Repeat("b", 40)}}, Head: "refs/heads/dev"}
	proof, err := w.h.ImportToDisk(t.Context(), git.ImportTarget{Organization: tg.Organization, Repository: live.ID}, req)
	if err != nil || d.repo != live.ID {
		t.Fatalf("the write: %+v %v", proof, err)
	}
	record := func(p git.ImportProof) error {
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.h.RecordImport(ctx, u, live.ID, p) })
	}
	refuseWrongProofs(t, w, record, proof, d, live.ID, tg, req)
	if err = record(proof); err != nil {
		t.Fatal(err)
	}
	if err = w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		r, _, ferr := w.h.Find(ctx, u, "live")
		if ferr == nil && r.DefaultBranch != "dev" {
			ferr = fmt.Errorf("the default branch is %q, want dev", r.DefaultBranch)
		}
		return ferr
	}); err != nil {
		t.Error(err)
	}
	if k := w.kinds(); k[len(k)-2] != git.KindDefaultBranchChanged {
		t.Errorf("the entries do not show the default branch change: %v", k)
	}
	if f := w.facts(t); fmt.Sprint(f["refs"], f["compared"]) != "1 1" {
		t.Errorf("the entry: %v", f)
	}
	if k := w.kinds(); k[len(k)-1] != git.KindImported {
		t.Errorf("entries %v", k)
	}
}

// refuseWrongProofs checks that an empty proof, the proof of another repository and a proof with a ref uncompared are all refused.
func refuseWrongProofs(t *testing.T, w *world, record func(git.ImportProof) error, proof git.ImportProof, d *importDisk, live uuid.UUID, tg git.ImportTarget, req git.ImportRequest) {
	t.Helper()
	err := record(git.ImportProof{})
	if !errors.Is(err, git.ErrImportUnproved) {
		t.Errorf("an empty proof: %v, want ErrImportUnproved", err)
	}
	other := w.mustCreate(t, w.a, "other")
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.h.RecordImport(ctx, u, other.ID, proof) }); !errors.Is(err, git.ErrImportUnproved) {
		t.Errorf("the proof of one repository for another: %v, want ErrImportUnproved", err)
	}
	d.short = true
	short, err := w.h.ImportToDisk(t.Context(), git.ImportTarget{Organization: tg.Organization, Repository: live}, req)
	d.short = false
	if err != nil {
		t.Fatal(err)
	}
	if err = record(short); !errors.Is(err, git.ErrImportUnproved) {
		t.Errorf("a proof with a ref uncompared: %v, want ErrImportUnproved", err)
	}
}
