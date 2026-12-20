package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// startRoot starts the Git transport on a root and stops it again, and says what the start answered.
func startRoot(t *testing.T, pool *data.Pool, root, holder string) error {
	t.Helper()
	args := gitArgs{listen: "127.0.0.1:0", root: root, binary: "/usr/bin/git", pool: pool, holder: holder}
	stop, err := startGit(t.Context(), slog.New(slog.DiscardHandler), gitTestClock(), args, versionRunner{},
		func(*role.Server) (http.Handler, error) { return http.NotFoundHandler(), nil })
	if err != nil {
		return err
	}
	grace, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return stop(grace)
}

func recordOf(t *testing.T, pool *data.Pool, holder string) data.StorageRecord {
	t.Helper()
	rec, ok, err := data.FindStorageRoot(t.Context(), pool, gitRootKind, holder)
	if err != nil || !ok {
		t.Fatalf("the record of %s: %v %v", holder, ok, err)
	}
	return rec
}

// The first start claims the root (a marker in it and a record in the database), the next start of the same root passes, a root of
// nothing in its place is refused, and a second holder is refused at its start (it goes through storage-adopt).
func TestTheGitRootIsClaimedAtTheFirstStartAndAnotherRootInItsPlaceIsRefused(t *testing.T) {
	pool := testlib.DataPool(t)
	first, second := privateRoot(t), privateRoot(t)
	if err := startRoot(t, pool, first, ""); err != nil {
		t.Fatal(err)
	}
	b, err := readMarker(first)
	if err != nil {
		t.Fatalf("the root has no marker: %v", err)
	}
	m, err := data.DecodeStorageMarker(b)
	if err != nil || m.Holder != defaultGitHolder || m.Kind != gitRootKind || m.ID != recordOf(t, pool, defaultGitHolder).ID {
		t.Fatalf("the marker %q (%v) against the record", b, err)
	}
	if err = startRoot(t, pool, first, ""); err != nil {
		t.Errorf("the same root again: %v", err)
	}
	if err = startRoot(t, pool, second, ""); !errors.Is(err, data.ErrForeignRoot) {
		t.Errorf("an empty root in the place of the claimed one: %v, want ErrForeignRoot", err)
	}
	if _, err = os.Stat(filepath.Join(second, ".storage-id")); err == nil {
		t.Error("a refused root was given a marker")
	}
	if err = startRoot(t, pool, second, "replica"); !errors.Is(err, data.ErrForeignRoot) {
		t.Errorf("a second holder that starts with a root of its own: %v, want ErrForeignRoot", err)
	}
}

// fakeDisk is a disk that makes a repository or fails.
type fakeDisk struct {
	gitmodule.Disk
	err error
}

func (d fakeDisk) Ensure(context.Context, uuid.UUID, uuid.UUID, string) error { return d.err }

// The root is marked in use once a repository has been put on it, and not before: a repository that failed leaves it unused.
func TestTheRootIsMarkedInUseOnlyAfterARepositoryWasPutOnIt(t *testing.T) {
	pool := testlib.DataPool(t)
	if err := startRoot(t, pool, privateRoot(t), ""); err != nil {
		t.Fatal(err)
	}
	failing := &markedDisk{Disk: fakeDisk{err: errors.New("no space")}, pool: pool, holder: defaultGitHolder}
	if err := failing.Ensure(t.Context(), uuid.New(), uuid.New(), "main"); err == nil || recordOf(t, pool, defaultGitHolder).InUse {
		t.Fatalf("a failed repository marked the root in use: %v", err)
	}
	ok := &markedDisk{Disk: fakeDisk{}, pool: pool, holder: defaultGitHolder}
	if err := ok.Ensure(t.Context(), uuid.New(), uuid.New(), "main"); err != nil || !recordOf(t, pool, defaultGitHolder).InUse {
		t.Fatalf("a repository on the root: %v, in use %v", err, recordOf(t, pool, defaultGitHolder).InUse)
	}
	if err := ok.Ensure(t.Context(), uuid.New(), uuid.New(), "main"); err != nil {
		t.Errorf("a second repository: %v", err)
	}
}

// adopt runs the host's command as the owner login, with the address in a file only its owner reads.
func adopt(t *testing.T, appURL, root string, flags ...string) (int, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "owner-url")
	if err := os.WriteFile(file, []byte(testlib.OwnerURL(t, appURL)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"storage-adopt", "-owner-database-url-file", file, "-owner-login", testlib.OwnerLogin, "-git-root", root, "-git-binary", "/usr/bin/git"}, flags...)
	var out, errOut bytes.Buffer
	code := run(t.Context(), t.Context(), args, &out, &errOut, wiring{gitRunner: versionRunner{}, clock: gitTestClock()})
	return code, out.String() + errOut.String()
}

// The operator's adopt mends a root put in the place of the claimed one in the direction named, and nothing is guessed: no
// direction, or both, is a usage error.
func TestStorageAdoptMendsARootInTheDirectionNamed(t *testing.T) {
	appURL := testlib.DatabaseURL(t)
	pool, err := data.Open(t.Context(), data.Config{URL: appURL, Name: "launchway-roots-test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	first, second := privateRoot(t), privateRoot(t)
	if err = startRoot(t, pool, first, ""); err != nil {
		t.Fatal(err)
	}
	if code, text := adopt(t, appURL, second); code == 0 {
		t.Errorf("an adopt with no direction: %q", text)
	}
	if code, text := adopt(t, appURL, second, "-trust-root", "-trust-database"); code == 0 {
		t.Errorf("an adopt with both directions: %q", text)
	}
	if code, text := adopt(t, appURL, second, "-trust-root"); code == 0 {
		t.Errorf("trust a root that has no marker: %q", text)
	}
	if code, text := adopt(t, appURL, second, "-trust-database"); code != 0 {
		t.Fatalf("trust the database: %d %q", code, text)
	}
	if err = startRoot(t, pool, second, ""); err != nil {
		t.Errorf("the root the operator adopted: %v", err)
	}
	// A second holder is made by the adopt, from its own root, and then starts.
	replica := privateRoot(t)
	if code, text := adopt(t, appURL, replica, "-git-holder", "replica", "-trust-root"); code != 0 {
		t.Fatalf("adopt a new holder: %d %q", code, text)
	}
	if err = startRoot(t, pool, replica, "replica"); err != nil {
		t.Errorf("the second holder after the adopt: %v", err)
	}
}

// A database restored from before the root was claimed holds no record of it while the root holds repositories: the server refuses
// to start, and the operator who has checked that the root is the right one tells the database so (the root's id is written into it),
// and then it starts.
func TestARestoredDatabaseIsToldWhichRootIsRightByTheOperator(t *testing.T) {
	appURL := testlib.DatabaseURL(t)
	pool, err := data.Open(t.Context(), data.Config{URL: appURL, Name: "launchway-roots-test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	root := privateRoot(t)
	if err = startRoot(t, pool, root, ""); err != nil {
		t.Fatal(err)
	}
	// The root holds a repository, as a root in use does.
	if err = os.MkdirAll(filepath.Join(root, "repositories", uuid.NewString(), "ab", uuid.NewString()), 0o700); err != nil {
		t.Fatal(err)
	}
	restoredURL := testlib.DatabaseURL(t) // another database, as a restore from before the claim leaves one
	restored, err := data.Open(t.Context(), data.Config{URL: restoredURL, Name: "launchway-roots-test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restored.Close)
	if err = startRoot(t, restored, root, ""); !errors.Is(err, data.ErrDatabaseBehind) {
		t.Fatalf("a root with repositories and a database that never heard of it: %v, want ErrDatabaseBehind", err)
	}
	if code, text := adopt(t, restoredURL, root, "-trust-root"); code == 0 {
		t.Fatalf("an adopt over a root with data and a database that disagrees, with no reason: %q", text)
	}
	code, text := adopt(t, restoredURL, root, "-trust-root", "-i-have-verified", "restored the database from the backup of 2027-01-01")
	if code != 0 || !strings.Contains(text, "reason: restored the database from the backup of 2027-01-01") {
		t.Fatalf("trust the root: %d %q (the reason is printed)", code, text)
	}
	if err = startRoot(t, restored, root, ""); err != nil {
		t.Errorf("the root after the database was told: %v", err)
	}
}

// readMarker reads the marker file of a root.
func readMarker(dir string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	b, rerr := root.ReadFile(".storage-id")
	return b, errors.Join(rerr, root.Close())
}

// importDisk is a disk that imports and says what it was given.
type importDisk struct {
	fakeDisk
	err error
}

func (d importDisk) Import(context.Context, uuid.UUID, uuid.UUID, gitmodule.ImportRequest) (gitmodule.ImportReport, error) {
	return gitmodule.ImportReport{Refs: 2, Compared: 2}, d.err
}

// What an import writes is data on the root: the root is marked in use once the import has written, not before, and a disk that
// does not import is said to.
func TestAnImportMarksTheRootInUseOnlyAfterItWrote(t *testing.T) {
	pool := testlib.DataPool(t)
	if err := startRoot(t, pool, privateRoot(t), ""); err != nil {
		t.Fatal(err)
	}
	failing := &markedDisk{Disk: importDisk{err: errors.New("no space")}, pool: pool, holder: defaultGitHolder}
	if _, err := failing.Import(t.Context(), uuid.New(), uuid.New(), gitmodule.ImportRequest{}); err == nil || recordOf(t, pool, defaultGitHolder).InUse {
		t.Fatalf("an import that failed marked the root in use: %v", err)
	}
	if _, err := (&markedDisk{Disk: fakeDisk{}, pool: pool, holder: defaultGitHolder}).Import(t.Context(), uuid.New(), uuid.New(), gitmodule.ImportRequest{}); !errors.Is(err, gitmodule.ErrImportUnsupported) {
		t.Errorf("a disk that does not import: %v", err)
	}
	ok := &markedDisk{Disk: importDisk{}, pool: pool, holder: defaultGitHolder}
	proof, err := ok.Import(t.Context(), uuid.New(), uuid.New(), gitmodule.ImportRequest{})
	if err != nil || proof.Refs != 2 || !recordOf(t, pool, defaultGitHolder).InUse {
		t.Fatalf("an import: %+v %v, in use %v", proof, err, recordOf(t, pool, defaultGitHolder).InUse)
	}
}

// The server's disk turns the module's request into the role's: a ref the role will not write comes back refused, an empty import of a
// repository on the real storage is proved.
func TestTheServersDiskImportsThroughTheRole(t *testing.T) {
	root := privateRoot(t)
	storage, err := role.NewStorage(t.Context(), root, testlib.NeedTool(t, "git"), gitRunner{clk: gitDoorClock{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := storage.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	disk, org, repo := importingDisk{storage}, uuid.New(), uuid.New()
	if err = disk.Ensure(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	bad := gitmodule.ImportRequest{Refs: []gitmodule.ImportedRef{{Name: "refs/changes/1", ID: strings.Repeat("a", 40)}}}
	if _, err = disk.Import(t.Context(), org, repo, bad); !errors.Is(err, role.ErrImportInput) {
		t.Errorf("a ref the role will not write: %v, want role.ErrImportInput", err)
	}
	absent := gitmodule.ImportRequest{Refs: []gitmodule.ImportedRef{{Name: "refs/heads/main", ID: strings.Repeat("a", 40)}}}
	if _, err = disk.Import(t.Context(), org, repo, absent); !errors.Is(err, role.ErrImportMissing) {
		t.Errorf("a valid ref to an object that is not there: %v, want role.ErrImportMissing", err)
	}
	proof, err := disk.Import(t.Context(), org, repo, gitmodule.ImportRequest{})
	if err != nil || proof.Refs != 0 || proof.Resumed {
		t.Errorf("an empty import: %+v %v", proof, err)
	}
}
