package kubernetes

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	if err := extractTar(root, stream, roomy); err == nil {
		t.Fatal("a file written through a link was accepted")
	}
	if _, err := os.Lstat(filepath.Join(root, "..", "victim")); err == nil {
		t.Fatal("the file was written outside the workspace")
	}
}

func TestAnAbsoluteLinkIsRefusedAndAnEscapingOneCannotBeWrittenThrough(t *testing.T) {
	stream := tarOf(t, &tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	if err := extractTar(t.TempDir(), stream, roomy); err == nil {
		t.Error("an absolute link was accepted")
	}
	// A relative link that climbs out of the workspace is refused as a link, so nothing can be read or written through it.
	dir := t.TempDir()
	stream = tarOf(t,
		&tar.Header{Name: "up", Typeflag: tar.TypeSymlink, Linkname: "../../outside"},
		&tar.Header{Name: "up/file", Typeflag: tar.TypeReg, Size: 4, Mode: 0o600},
	)
	if err := extractTar(dir, stream, roomy); err == nil {
		t.Error("a link that leaves the workspace was accepted")
	}
}

// TestALinkThatLeavesTheWorkspaceIsRefusedWhateverItsPath checks that a link is judged from its own directory: one that climbs out of the
// workspace from a subdirectory is refused, and one that stays inside is kept.
func TestALinkThatLeavesTheWorkspaceIsRefusedWhateverItsPath(t *testing.T) {
	out := tarOf(t, &tar.Header{Name: "a/b/up", Typeflag: tar.TypeSymlink, Linkname: "../../../x"})
	if err := extractTar(t.TempDir(), out, roomy); err == nil {
		t.Error("a link in a subdirectory that climbs out of the workspace was accepted")
	}
	in := tarOf(t, &tar.Header{Name: "a/b/in", Typeflag: tar.TypeSymlink, Linkname: "../c"})
	dir := t.TempDir()
	if err := extractTar(dir, in, roomy); err != nil {
		t.Fatalf("a link that stays inside the workspace was refused: %v", err)
	}
	if target, err := os.Readlink(filepath.Join(dir, "a", "b", "in")); err != nil || target != "../c" {
		t.Errorf("the link is %q (%v): want it kept as it was", target, err)
	}
}

// copyBackOf is a copy back of a tar stream over a workspace, made as receiveWorkspace makes it: the stream is extracted into a staging
// directory, and the workspace is replaced only once that succeeds.
func copyBackOf(workspace string, r io.Reader, lim copyLimits) error {
	staged, err := stageTree(workspace)
	if err != nil {
		return err
	}
	if err := extractTar(staged, r, lim); err != nil {
		return errors.Join(err, os.RemoveAll(staged))
	}
	return publishTree(staged, workspace)
}

func TestANameOutsideTheWorkspaceIsRefused(t *testing.T) {
	for _, name := range []string{"../x", "/abs/x"} {
		stream := tarOf(t, &tar.Header{Name: name, Typeflag: tar.TypeReg, Size: 4, Mode: 0o600})
		if err := extractTar(t.TempDir(), stream, roomy); err == nil {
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
	if err := copyBackOf(dst, &buf, roomy); err != nil {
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

// TestACopyBackOverEachLimitIsWorkspaceTooLarge checks that an archive which passes any one of the three limits is refused with
// ErrWorkspaceTooLarge, and that one within all three is extracted.
func TestACopyBackOverEachLimitIsWorkspaceTooLarge(t *testing.T) {
	big := strings.Repeat("x", 2000)
	archive := func(bodies ...string) *bytes.Buffer {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		for i, b := range bodies {
			name := "f" + strconv.Itoa(i)
			if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(b))}); err != nil {
				t.Fatal(err)
			}
			writeBody(t, tw, b)
		}
		closeTar(t, tw)
		return &buf
	}
	cases := map[string]struct {
		lim    copyLimits
		bodies []string
		fail   bool
	}{
		"within all three": {copyLimits{archive: 1 << 20, extracted: 1 << 20, entries: 10}, []string{big}, false},
		"archive bytes":    {copyLimits{archive: 1000, extracted: 1 << 20, entries: 10}, []string{big}, true},
		"extracted bytes":  {copyLimits{archive: 1 << 20, extracted: 1000, entries: 10}, []string{big}, true},
		"entries":          {copyLimits{archive: 1 << 20, extracted: 1 << 20, entries: 1}, []string{"a", "b"}, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := extractTar(t.TempDir(), archive(c.bodies...), c.lim)
			if c.fail != errors.Is(err, ErrWorkspaceTooLarge) {
				t.Fatalf("err %v: want ErrWorkspaceTooLarge=%v", err, c.fail)
			}
			if !c.fail && err != nil {
				t.Fatal(err)
			}
		})
	}
}
