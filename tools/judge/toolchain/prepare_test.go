package toolchain_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/toolchain"
)

// shellTreeHash is the hash as the shell judge computes it (scripts/ci/judge.sh, tc_print).
const shellTreeHash proc.Script = `{ find . -type f -print0 | LC_ALL=C sort -z | xargs -0 -P4 -n200 sha256sum; find . -type l -printf '%p -> %l\n' | LC_ALL=C sort; } | LC_ALL=C sort | sha256sum | cut -d' ' -f1`

func tree(t *testing.T) string {
	t.Helper()
	dir := testlib.WriteTree(t, map[string]string{"VERSION": "go1.0.0\n", "bin/go": "binary", "src/a b/c.go": "package c\n", "src/back\\slash": "x", "pkg/Z": "", "pkg/a": "a"})
	if err := os.Symlink("../bin/go", filepath.Join(dir, "pkg", "link")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTreeHashIsTheShellJudges(t *testing.T) {
	testlib.NeedTool(t, "sha256sum")
	dir := tree(t)
	res, err := proc.Shell(t.Context(), proc.ShellCommand{Script: shellTreeHash, Dir: dir, Env: []string{"PATH=/usr/bin:/bin"}, Timeout: proc.MaxTimeout})
	if err != nil {
		t.Fatal(err)
	}
	got, err := toolchain.TreeHash(dir)
	if err != nil || got != strings.TrimSpace(string(res.Stdout)) {
		t.Fatalf("got %s %v, the shell judge's %s", got, err, res.Stdout)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "a"), []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := toolchain.TreeHash(dir); err != nil || changed == got {
		t.Fatalf("a changed file kept the hash: %v", err)
	}
}

func TestReleaseAndPin(t *testing.T) {
	if r, err := toolchain.Release([]byte("module m\n\ngo 1.27.5\n\ntoolchain go1.28.0\n")); err != nil || r != "go1.27.5" {
		t.Fatalf("got %s %v", r, err)
	}
	for _, bad := range []string{"module m\n", "module m\ngo 1.27\n"} {
		if _, err := toolchain.Release([]byte(bad)); !errors.Is(err, toolchain.ErrNoRelease) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	pins := []byte("# comment\ngo1.27.5 linux/amd64 aaa bbb\ngo1.27.5 linux/arm64 ccc ddd\n")
	if p, err := toolchain.FindPin(pins, "go1.27.5", "linux/arm64"); err != nil || p.Archive != "ccc" || p.Tree != "ddd" || p.ArchiveName() != "go1.27.5.linux-arm64.tar.gz" {
		t.Fatalf("got %+v %v", p, err)
	}
	if _, err := toolchain.FindPin(pins, "go1.27.6", "linux/amd64"); !errors.Is(err, toolchain.ErrNoPin) {
		t.Fatalf("got %v", err)
	}
	if _, err := toolchain.Platform(); err != nil {
		t.Fatal(err)
	}
}

// archive packs a tree as the official archives do, under go/.
func archive(t *testing.T, files map[string]string, extra ...*tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: "go/" + name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	for _, h := range extra {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func cleanup(t *testing.T, dir string) {
	t.Helper()
	t.Cleanup(func() {
		if err := toolchain.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
}

func TestPrepareTakesTheHostsGoOnlyWithThePinnedHash(t *testing.T) {
	host := tree(t)
	want, err := toolchain.TreeHash(host)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "goroot")
	cleanup(t, dest)
	if err := toolchain.Prepare(toolchain.Pin{Tree: want}, dest, host, filepath.Join(t.TempDir(), "none.tar.gz")); err != nil {
		t.Fatal(err)
	}
	if err := toolchain.Check(dest, toolchain.Pin{Tree: want}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "VERSION"), []byte("x"), 0o600); err == nil {
		t.Fatal("the copy is writable")
	}
	other := filepath.Join(t.TempDir(), "goroot")
	if err := toolchain.Prepare(toolchain.Pin{Tree: "0"}, other, host, filepath.Join(t.TempDir(), "none.tar.gz")); !errors.Is(err, toolchain.ErrNone) {
		t.Fatalf("a host Go with another hash and no archive: %v", err)
	}
	if _, err := os.Stat(other); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the refused copy was left behind")
	}
}

func TestPrepareUnpacksOnlyThePinnedArchive(t *testing.T) {
	data := archive(t, map[string]string{"VERSION": "go1.0.0\n", "bin/go": "binary"},
		&tar.Header{Name: "go/../escape", Typeflag: tar.TypeReg}, &tar.Header{Name: "go/lib/link", Linkname: "../bin/go", Typeflag: tar.TypeSymlink})
	file := filepath.Join(t.TempDir(), "go.tar.gz")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	ref := filepath.Join(t.TempDir(), "ref")
	if err := os.MkdirAll(filepath.Join(ref, "bin"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"VERSION": "go1.0.0\n", "bin/go": "binary"} {
		if err := os.WriteFile(filepath.Join(ref, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(ref, "lib"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../bin/go", filepath.Join(ref, "lib", "link")); err != nil {
		t.Fatal(err)
	}
	treeSum, err := toolchain.TreeHash(ref)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "goroot")
	cleanup(t, dest)
	if err := toolchain.Prepare(toolchain.Pin{Archive: sum(data), Tree: treeSum}, dest, "", file); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(dest), "escape")); err == nil {
		t.Fatal("an entry was written outside the toolchain")
	}
	bad := filepath.Join(t.TempDir(), "goroot")
	if err := toolchain.Prepare(toolchain.Pin{Archive: "0", Tree: treeSum}, bad, "", file); !errors.Is(err, toolchain.ErrArchive) {
		t.Fatalf("an archive with another hash: %v", err)
	}
	if err := toolchain.Prepare(toolchain.Pin{Archive: sum(data), Tree: "0"}, bad, "", file); !errors.Is(err, toolchain.ErrTree) {
		t.Fatalf("an archive whose tree has another hash: %v", err)
	}
}
