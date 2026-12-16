package kubernetes

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// tarOf writes the entries as a tar stream, each of the given type, name and link target.
func tarOf(t *testing.T, entries ...*tar.Header) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, h := range entries {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte("body")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func TestAWriteThroughALinkIsRefused(t *testing.T) {
	root := t.TempDir()
	stream := tarOf(t,
		&tar.Header{Name: "escape", Typeflag: tar.TypeSymlink, Linkname: ".."},
		&tar.Header{Name: "escape/victim", Typeflag: tar.TypeReg, Size: 4, Mode: 0o600},
	)
	if err := extractTar(root, stream); err == nil {
		t.Fatal("a file written through a link was accepted")
	}
	if _, err := os.Lstat(filepath.Join(root, "..", "victim")); err == nil {
		t.Fatal("the file was written outside the workspace")
	}
}

func TestAnAbsoluteLinkIsRefusedAndAnEscapingOneCannotBeWrittenThrough(t *testing.T) {
	stream := tarOf(t, &tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	if err := extractTar(t.TempDir(), stream); err == nil {
		t.Error("an absolute link was accepted")
	}
	// A relative link that climbs out of the workspace is kept as a link, but a file written through it is refused by the root.
	dir := t.TempDir()
	stream = tarOf(t,
		&tar.Header{Name: "up", Typeflag: tar.TypeSymlink, Linkname: "../../outside"},
		&tar.Header{Name: "up/file", Typeflag: tar.TypeReg, Size: 4, Mode: 0o600},
	)
	if err := extractTar(dir, stream); err == nil {
		t.Error("a file was written through a link that leaves the workspace")
	}
}

func TestANameOutsideTheWorkspaceIsRefused(t *testing.T) {
	for _, name := range []string{"../x", "/abs/x"} {
		stream := tarOf(t, &tar.Header{Name: name, Typeflag: tar.TypeReg, Size: 4, Mode: 0o600})
		if err := extractTar(t.TempDir(), stream); err == nil {
			t.Errorf("the name %q was accepted", name)
		}
	}
}

func TestAWorkspaceComesBackWhole(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "a", "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a", "b", "f"), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("b", filepath.Join(src, "a", "link")); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := writeTree(&buf, src); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "ws")
	if err := os.Mkdir(dst, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "stale"), []byte("gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := replaceTree(dst, &buf); err != nil {
		t.Fatal(err)
	}
	if got, err := readUnder(dst, "a/b/f"); err != nil || string(got) != "kept" {
		t.Errorf("the file came back as %q (%v)", got, err)
	}
	if target, err := os.Readlink(filepath.Join(dst, "a", "link")); err != nil || target != "b" {
		t.Errorf("the link came back as %q (%v)", target, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "stale")); !os.IsNotExist(err) {
		t.Errorf("a file the workspace no longer has is still there: %v", err)
	}
}
