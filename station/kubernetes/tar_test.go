package kubernetes

import (
	"archive/tar"
	"bytes"
	"context"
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
	if err := extractTar(t.Context(), root, stream, roomy); err == nil {
		t.Fatal("a file written through a link was accepted")
	}
	if _, err := os.Lstat(filepath.Join(root, "..", "victim")); err == nil {
		t.Fatal("the file was written outside the workspace")
	}
}

func TestAnAbsoluteLinkIsRefusedAndAnEscapingOneCannotBeWrittenThrough(t *testing.T) {
	stream := tarOf(t, &tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	if err := extractTar(t.Context(), t.TempDir(), stream, roomy); err == nil {
		t.Error("an absolute link was accepted")
	}
	// A relative link that climbs out of the workspace is refused as a link, so nothing can be read or written through it.
	dir := t.TempDir()
	stream = tarOf(t,
		&tar.Header{Name: "up", Typeflag: tar.TypeSymlink, Linkname: "../../outside"},
		&tar.Header{Name: "up/file", Typeflag: tar.TypeReg, Size: 4, Mode: 0o600},
	)
	if err := extractTar(t.Context(), dir, stream, roomy); err == nil {
		t.Error("a link that leaves the workspace was accepted")
	}
}

// TestALinkThatLeavesTheWorkspaceIsRefusedWhateverItsPath checks that a link is judged from its own directory: one that climbs out of the
// workspace from a subdirectory is refused, and one that climbs inside it is kept.
func TestALinkThatLeavesTheWorkspaceIsRefusedWhateverItsPath(t *testing.T) {
	out := tarOf(t, &tar.Header{Name: "a/b/up", Typeflag: tar.TypeSymlink, Linkname: "../../../x"})
	if err := extractTar(t.Context(), t.TempDir(), out, roomy); err == nil {
		t.Error("a link in a subdirectory that climbs out of the workspace was accepted")
	}
	in := tarOf(t,
		&tar.Header{Name: "a/c", Typeflag: tar.TypeReg, Size: 4, Mode: 0o600},
		&tar.Header{Name: "a/b/in", Typeflag: tar.TypeSymlink, Linkname: "../c"},
	)
	dir := t.TempDir()
	if err := extractTar(t.Context(), dir, in, roomy); err != nil {
		t.Fatalf("a link that stays inside the workspace was refused: %v", err)
	}
	if target, err := os.Readlink(filepath.Join(dir, "a", "b", "in")); err != nil || target != "../c" {
		t.Errorf("the link is %q (%v): want it kept as it was", target, err)
	}
}

// TestALinkThatClimbsByItsTextIsRefused checks the text rule: a target that is absolute, or that joined to the link's directory leads above
// the root, is refused wherever it is written.
func TestALinkThatClimbsByItsTextIsRefused(t *testing.T) {
	cases := []struct{ name, target string }{
		{"in", ".."}, {"a/b/in", "../../.."}, {"a/b", "../../etc"}, {"a/in", "x/../../.."}, {"in", "/etc/passwd"}, {"a/b/in", "/"},
	}
	for _, c := range cases {
		stream := tarOf(t, link(c.name, c.target))
		if err := extractTar(t.Context(), t.TempDir(), stream, roomy); err == nil {
			t.Errorf("the link %q -> %q was accepted", c.name, c.target)
		}
	}
	for _, c := range []struct{ name, target string }{{"in", "..x"}, {"in", "x.."}, {"in", ".hidden"}} {
		stream := tarOf(t, link(c.name, c.target))
		if err := extractTar(t.Context(), t.TempDir(), stream, roomy); err != nil {
			t.Errorf("the link %q -> %q was refused: %v", c.name, c.target, err)
		}
	}
}

// entriesOf is the number of entries of dir.
func entriesOf(t *testing.T, dir string) int {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

func link(name, target string) *tar.Header {
	return &tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: target}
}

func regular(name string) *tar.Header {
	return &tar.Header{Name: name, Typeflag: tar.TypeReg, Size: 4, Mode: 0o600}
}

func directory(name string) *tar.Header {
	return &tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o700}
}

// TestALinkChainThatLeavesTheWorkspaceIsRefused is the chain that text alone passes: x points at the workspace itself, and y at the parent
// of x, which is the parent of the workspace. The pair in both orders, a longer chain, one through a subdirectory, a chain of climbing links
// that ends outside, and a link to nothing that climbs are refused, and nothing is published.
func TestALinkChainThatLeavesTheWorkspaceIsRefused(t *testing.T) {
	chains := map[string][]*tar.Header{
		"the pair":         {link("x", "."), link("y", "x/..")},
		"the other order":  {link("y", "x/.."), link("x", ".")},
		"a long chain":     {link("a", "."), link("b", "a/.."), link("c", "b/.."), link("d", "c/.."), link("e", "d/..")},
		"in a directory":   {directory("d/"), link("d/x", ".."), link("y", "d/x/..")},
		"climbing links":   {directory("a/"), directory("a/b/"), link("a/b/l1", "../.."), link("a/m", "b/l1/.."), link("n", "a/m")},
		"dangling climbs":  {link("y", "m/../x/../q")},
		"a cycle":          {link("p", "q"), link("q", "p")},
		"a link in a link": {link("x", "."), link("y", "x/x/x/x/.."), link("z", "y")},
	}
	for name, entries := range chains {
		t.Run(name, func(t *testing.T) {
			ws := filepath.Join(t.TempDir(), "ws")
			if err := os.Mkdir(ws, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(ws, "keep"), []byte("kept"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := copyBackOf(ws, tarOf(t, entries...), roomy); err == nil {
				t.Fatal("a chain of links that leaves the workspace was accepted")
			}
			if got, err := readUnder(ws, "keep"); err != nil || string(got) != "kept" {
				t.Errorf("the workspace changed after a refused copy back: %q (%v)", got, err)
			}
		})
	}
}

// TestLinksThatStayInTheWorkspaceAreKept checks what real trees hold: the links of a package manager, which climb out of their own
// directory and stay in the tree, and links to nothing that do not climb.
func TestLinksThatStayInTheWorkspaceAreKept(t *testing.T) {
	cases := map[string][]*tar.Header{
		"a bin link": {
			directory("node_modules/"), directory("node_modules/.bin/"), directory("node_modules/tool/"), directory("node_modules/tool/bin/"),
			regular("node_modules/tool/bin/tool.js"), link("node_modules/.bin/tool", "../tool/bin/tool.js"),
		},
		"a store link": {
			directory("node_modules/a/node_modules/"), directory("node_modules/.pnpm/b@1/node_modules/b/"),
			link("node_modules/a/node_modules/b", "../../.pnpm/b@1/node_modules/b"),
		},
		"a dangling link":        {link("latest", "builds/none")},
		"a link to its own root": {link("self", ".")},
		"a link to a link":       {regular("f"), link("one", "f"), link("two", "one")},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			if err := extractTar(t.Context(), t.TempDir(), tarOf(t, entries...), roomy); err != nil {
				t.Fatalf("a tree whose links stay inside it was refused: %v", err)
			}
		})
	}
}

// TestCheckLinksRefusesAnyLinkThatLeavesTheTree checks the walk of the finished tree on its own, with links built in the directory: an
// absolute link, a loop, a chain whose last link climbs, and a link to nothing that climbs. A link to nothing that stays down is kept.
func TestCheckLinksRefusesAnyLinkThatLeavesTheTree(t *testing.T) {
	bad := map[string][][2]string{
		"the pair":        {{"x", "."}, {"y", "x/.."}},
		"absolute":        {{"abs", "/etc/passwd"}},
		"a loop":          {{"p", "q"}, {"q", "p"}},
		"up":              {{"up", ".."}},
		"through a":       {{"d", "."}, {"e", "d/d/d/.."}},
		"dangling climbs": {{"y", "m/../x/../q"}},
	}
	for name, links := range bad {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for _, l := range links {
				if err := os.Symlink(l[1], filepath.Join(dir, l[0])); err != nil {
					t.Fatal(err)
				}
			}
			if err := checkLinks(t.Context(), dir); err == nil {
				t.Error("a tree with a link that leaves it was accepted")
			}
		})
	}
	dir := t.TempDir()
	for _, l := range [][2]string{{"dangling", "nothing/here"}, {"self", "."}, {"file", "target"}} {
		if err := os.Symlink(l[1], filepath.Join(dir, l[0])); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "target"), []byte("t"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkLinks(t.Context(), dir); err != nil {
		t.Errorf("links that stay inside the tree were refused: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := checkLinks(ctx, dir); !errors.Is(err, context.Canceled) {
		t.Errorf("the walk with a canceled context: %v", err)
	}
}

// TestEntriesUnderOneDeepDirectoryAreNotLookedUpAgain checks that the directories of a name are looked up once per extraction: 2000 files
// under one directory 200 levels deep cost the lookups of the 200 levels, not 200 for each file.
func TestEntriesUnderOneDeepDirectoryAreNotLookedUpAgain(t *testing.T) {
	deep := strings.TrimSuffix(dirName(200, 2), "/")
	var entries []*tar.Header
	for i := range 2000 {
		entries = append(entries, regular(deep+"/f"+strconv.Itoa(i)))
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	x := newExtraction(root)
	if err := x.run(t.Context(), tarOf(t, entries...), copyLimits{archive: 1 << 30, extracted: 1 << 30, entries: 5000}); err != nil {
		t.Fatal(err)
	}
	if x.lstats > 250 {
		t.Errorf("%d lookups for 2000 entries under one directory 200 levels deep, want about 200", x.lstats)
	}
}

// TestAnEntryNamedLikeALinkOrADirectoryIsNotReplaced checks that a directory entry later replaced by a link, and a link later replaced by a
// directory or a file, are refused: nothing that is in the tree is changed by a later entry of another kind.
func TestAnEntryNamedLikeALinkOrADirectoryIsNotReplaced(t *testing.T) {
	dirEntry := func(n string) *tar.Header { return &tar.Header{Name: n, Typeflag: tar.TypeDir, Mode: 0o700} }
	file := func(n string) *tar.Header { return &tar.Header{Name: n, Typeflag: tar.TypeReg, Size: 4, Mode: 0o600} }
	cases := map[string][]*tar.Header{
		"a directory then a link":       {dirEntry("d/"), link("d", "elsewhere")},
		"a link then a directory":       {link("l", "sub"), dirEntry("l/")},
		"a link then a file":            {link("l", "sub"), file("l")},
		"a link then a file under it":   {dirEntry("sub/"), link("l", "sub"), file("l/f")},
		"a directory then a hard link":  {dirEntry("d/"), {Name: "h", Typeflag: tar.TypeLink, Linkname: "d"}},
		"a hard link to a path outside": {{Name: "h", Typeflag: tar.TypeLink, Linkname: "../../etc/passwd"}},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			if err := extractTar(t.Context(), t.TempDir(), tarOf(t, entries...), roomy); err == nil {
				t.Error("the later entry was accepted")
			}
		})
	}
}

// dirName is a name of the given number of elements of the given width, each followed by a slash.
func dirName(elements, width int) string {
	return strings.Repeat(strings.Repeat("d", width-1)+"/", elements)
}

// TestANameOrATargetOverTheLimitsIsRefused checks the bounds of one entry: 4096 bytes of name, 256 levels of depth, 4096 bytes of link
// target. One at a limit is taken, one over it is refused.
func TestANameOrATargetOverTheLimitsIsRefused(t *testing.T) {
	dirHeader := func(name string) *tar.Header { return &tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o700} }
	cases := map[string]struct {
		h    *tar.Header
		fail bool
	}{
		"name at the byte limit":   {dirHeader(dirName(256, 16)), false},
		"name over the byte limit": {dirHeader(dirName(256, 17)), true},
		"depth at the limit":       {dirHeader(dirName(256, 2)), false},
		"depth over the limit":     {dirHeader(dirName(257, 2)), true},
		"a very deep name":         {dirHeader(dirName(50000, 2)), true},
		"a very long name":         {dirHeader(strings.Repeat("d", 100000)), true},
		"link at the limit":        {link("l", strings.Repeat("a", 4096)), false},
		"link over the limit":      {link("l", strings.Repeat("a", 4097)), true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := checkName(c.h)
			if (err != nil) != c.fail {
				t.Fatalf("checkName: err %v, want a refusal=%v", err, c.fail)
			}
			if !c.fail {
				return
			}
			// Through the extraction the entry is refused, and quickly: before any directory is made for it.
			dir := t.TempDir()
			if xerr := extractTar(t.Context(), dir, tarOf(t, c.h), roomy); xerr == nil {
				t.Fatal("extractTar accepted it")
			}
			if n := entriesOf(t, dir); n != 0 {
				t.Errorf("a refused name left %d entries in the workspace", n)
			}
		})
	}
}

// TestAWholeTreeAtTheNameLimitsIsExtracted checks that a name at both the byte and the depth limit is extracted, not only passed by
// checkName.
func TestAWholeTreeAtTheNameLimitsIsExtracted(t *testing.T) {
	dir := t.TempDir()
	name := dirName(256, 16)
	if err := extractTar(t.Context(), dir, tarOf(t, &tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o700}), roomy); err != nil {
		t.Fatalf("a name at the limits was refused: %v", err)
	}
}

// TestAnExtractionThatIsCanceledStopsAtOnce checks that the context is read: a canceled one ends the extraction before it makes anything.
func TestAnExtractionThatIsCanceledStopsAtOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dir := t.TempDir()
	stream := tarOf(t, &tar.Header{Name: "a/b/c/", Typeflag: tar.TypeDir, Mode: 0o700})
	if err := extractTar(ctx, dir, stream, roomy); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v: want the context's end", err)
	}
	if n := entriesOf(t, dir); n != 0 {
		t.Errorf("a canceled extraction made %d entries", n)
	}
	// A context that ends between the directories of one name stops the making of the rest.
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := newExtraction(root).makeDirs(ctx, "a/b/c"); !errors.Is(err, context.Canceled) {
		t.Errorf("makeDirs with a canceled context: %v", err)
	}
	if _, err := root.Lstat("a"); err == nil {
		t.Error("makeDirs made a directory after its context ended")
	}
}

// TestAPublishThatCannotMoveTheNewTreeKeepsTheOldOne checks that the workspace's old tree is not removed before the new one is in place.
func TestAPublishThatCannotMoveTheNewTreeKeepsTheOldOne(t *testing.T) {
	parent := t.TempDir()
	ws := filepath.Join(parent, "ws")
	if err := os.Mkdir(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "keep"), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := publishTree(filepath.Join(parent, "missing"), ws); err == nil {
		t.Fatal("a publish of a tree that is not there reported no error")
	}
	if got, err := readUnder(ws, "keep"); err != nil || string(got) != "kept" {
		t.Errorf("the workspace was lost: %q (%v)", got, err)
	}
	if n := entriesOf(t, parent); n != 1 {
		t.Errorf("a failed publish left %d entries beside the workspace, want only the workspace", n)
	}
}

// TestAPublishLeavesNothingBesideTheWorkspace checks the happy path: the new tree is in, and the old tree and the staging directory are gone.
func TestAPublishLeavesNothingBesideTheWorkspace(t *testing.T) {
	parent := t.TempDir()
	ws := filepath.Join(parent, "ws")
	if err := os.Mkdir(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "old"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyBackOf(ws, tarOf(t, &tar.Header{Name: "new", Typeflag: tar.TypeReg, Size: 4, Mode: 0o600}), roomy); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws, "old")); err == nil {
		t.Error("the old tree is still the workspace")
	}
	if n := entriesOf(t, parent); n != 1 {
		t.Errorf("%d entries beside the workspace, want only the workspace", n)
	}
}

// TestACopyBackRemovesNothingBesideTheWorkspace checks that a copy back leaves the staging and set-aside directories of another attempt
// alone, and that a publish over a missing workspace still puts the new tree in.
func TestACopyBackRemovesNothingBesideTheWorkspace(t *testing.T) {
	parent := t.TempDir()
	ws := filepath.Join(parent, "ws")
	others := []string{"ws.out-111", "ws.old-222"}
	for _, d := range others {
		if err := os.Mkdir(filepath.Join(parent, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// The workspace is missing, as it is while another attempt's publish is between its renames.
	if err := copyBackOf(ws, tarOf(t, regular("new")), roomy); err != nil {
		t.Fatal(err)
	}
	if got, err := readUnder(ws, "new"); err != nil || string(got) != "body" {
		t.Errorf("the new tree is not the workspace: %q (%v)", got, err)
	}
	for _, d := range others {
		if _, err := os.Stat(filepath.Join(parent, d)); err != nil {
			t.Errorf("%s beside the workspace was removed: %v", d, err)
		}
	}
	// The same over a failed copy back.
	if err := copyBackOf(ws, strings.NewReader("not a tar archive at all, just text padding to fill a block of it"), roomy); err == nil {
		t.Fatal("a stream that is not a tar archive was accepted")
	}
	for _, d := range others {
		if _, err := os.Stat(filepath.Join(parent, d)); err != nil {
			t.Errorf("%s beside the workspace was removed by a failed copy back: %v", d, err)
		}
	}
}

// TestClimbsOutReadsOnlyTheText checks the text rule on its own, as the walk of the finished tree masks it in an extraction.
func TestClimbsOutReadsOnlyTheText(t *testing.T) {
	cases := []struct {
		name, target string
		out          bool
	}{
		{"l", "..", true},
		{"l", "../x", true},
		{"a/b", "../../etc", true},
		{"a/b/l", "../../../x", true},
		{"a/l", "x/../../..", true},
		{"a/b", "../c", false},
		{"a/b", "c/d", false},
		{"l", "x/..", false},
		{"a/b", "..", false},
		{"a/b", "../..", true},
		{"l", "..x", false},
	}
	for _, c := range cases {
		if got := climbsOut(c.name, c.target); got != c.out {
			t.Errorf("climbsOut(%q, %q) = %v, want %v", c.name, c.target, got, c.out)
		}
	}
}

// copyBackOf is a copy back of a tar stream over a workspace, made as receiveWorkspace makes it: the stream is extracted into a staging
// directory, and the workspace is replaced only once that succeeds.
func copyBackOf(workspace string, r io.Reader, lim copyLimits) error {
	staged, err := stageTree(workspace)
	if err != nil {
		return err
	}
	if err := extractTar(context.Background(), staged, r, lim); err != nil {
		return errors.Join(err, os.RemoveAll(staged))
	}
	return publishTree(staged, workspace)
}

func TestANameOutsideTheWorkspaceIsRefused(t *testing.T) {
	for _, name := range []string{"../x", "/abs/x"} {
		stream := tarOf(t, &tar.Header{Name: name, Typeflag: tar.TypeReg, Size: 4, Mode: 0o600})
		if err := extractTar(t.Context(), t.TempDir(), stream, roomy); err == nil {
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
			err := extractTar(t.Context(), t.TempDir(), archive(c.bodies...), c.lim)
			if c.fail != errors.Is(err, ErrWorkspaceTooLarge) {
				t.Fatalf("err %v: want ErrWorkspaceTooLarge=%v", err, c.fail)
			}
			if !c.fail && err != nil {
				t.Fatal(err)
			}
		})
	}
}
