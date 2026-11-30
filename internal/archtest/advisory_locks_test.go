package archtest

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every advisory lock number is named in internal/store/locks.go: the numbers are one key space for the whole database, and
// a literal in another file can be, and was, the number of another lock.
func TestAdvisoryLockNumbersAreOnlyInTheRegistry(t *testing.T) {
	root := repoRoot(t)
	literal := regexp.MustCompile(`pg_(try_)?advisory_(xact_)?(lock|unlock)(_shared)?\(\s*[0-9]`)
	fixed := regexp.MustCompile(`\b71234[0-9][0-9]\b`)
	for _, dir := range []string{"internal", "cmd"} {
		_ = filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			if rel == filepath.Join("internal", "store", "locks.go") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			if literal.Match(b) {
				t.Errorf("%s calls an advisory lock with a literal number: name it in internal/store/locks.go", rel)
			}
			if fixed.Match(b) {
				t.Errorf("%s holds a fixed advisory lock number: use the name in internal/store/locks.go", rel)
			}
			return nil
		})
	}
}
