package gate

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// Intact reads a gate's tree with plain file reads and names the first protected path that is not as the base has it:
// a file of the base with other content, another mode or of another kind, or a file under a protected directory, or a
// protected file, that the base does not have. reference is the judge's own export of the base's protected files, made
// before any run, which no run can reach. It returns "" when every protected path is the base's.
func Intact(tree, reference string, expected []Expected, protected []string) (why string) {
	ref, err := os.OpenRoot(reference)
	if err != nil {
		return "(the reference cannot be read)"
	}
	root, err := os.OpenRoot(tree)
	if err != nil {
		if ref.Close() != nil {
			return "(the reference cannot be closed)"
		}
		return "(the tree cannot be read)"
	}
	defer func() {
		if errors.Join(root.Close(), ref.Close()) != nil && why == "" {
			why = "(the tree cannot be closed)"
		}
	}()
	for _, e := range expected {
		if why := intactFile(root, ref, e); why != "" {
			return why
		}
	}
	return extraFile(root, expected, protected)
}

func intactFile(root, ref *os.Root, e Expected) string {
	info, err := root.Lstat(e.Path)
	if err != nil {
		return e.Path
	}
	if e.Mode == "120000" {
		got, linkErr := root.Readlink(e.Path)
		want, refErr := ref.Readlink(e.Path)
		if linkErr != nil || refErr != nil || got != want || info.Mode()&fs.ModeSymlink == 0 {
			return e.Path
		}
		return ""
	}
	if !info.Mode().IsRegular() {
		return e.Path
	}
	got, err := root.ReadFile(e.Path)
	want, refErr := ref.ReadFile(e.Path)
	if err != nil || refErr != nil || !bytes.Equal(got, want) {
		return e.Path
	}
	if (e.Mode == "100755") != (info.Mode().Perm()&0o111 != 0) {
		return e.Path + " (mode)"
	}
	return ""
}

// extraFile names the first file under a protected directory, or protected file, that the base does not have.
func extraFile(root *os.Root, expected []Expected, protected []string) string {
	want := map[string]bool{}
	for _, e := range expected {
		want[e.Path] = true
	}
	for _, entry := range protected {
		dir, isDir := strings.CutSuffix(entry, "/")
		if !isDir {
			if _, err := root.Lstat(entry); err == nil && !want[entry] {
				return entry
			}
			continue
		}
		var found []string
		err := fs.WalkDir(root.FS(), dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				found = append(found, p)
			}
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return entry + " (listing)"
		}
		slices.Sort(found)
		for _, p := range found {
			if !want[p] {
				return p
			}
		}
	}
	return ""
}
