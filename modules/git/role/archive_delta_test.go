package role

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// noise is bytes that do not compress, the same on every run.
func noise(n int) string {
	out := make([]byte, 0, n+sha256.Size)
	var block [8]byte
	for i := uint64(0); len(out) < n; i++ {
		binary.BigEndian.PutUint64(block[:], i)
		sum := sha256.Sum256(block[:])
		out = append(out, sum[:]...)
	}
	return string(out[:n])
}

// A ref with a large file that Git keeps as a delta is not archived, since Git would put it together in memory; the version that is
// kept whole is.
func TestARefWithALargeFileKeptAsADeltaIsNotArchived(t *testing.T) {
	hs := newHistory(t)
	large := noise(33 << 20)
	hs.commit("one", map[string]string{"large.bin": large})
	hs.commit("two", map[string]string{"large.bin": large + "more\n"})
	hs.push()
	hs.bare("repack", "-adfq")
	if bases := hs.bare("cat-file", "--batch-check=%(deltabase)", "--batch-all-objects", "--unordered"); strings.Trim(bases, "0\n") == "" {
		t.Fatal("the repack made no delta, so there is nothing to test")
	}
	kept := 0
	for _, rev := range []string{"main", "main~1"} {
		id := strings.TrimSpace(hs.bare("rev-parse", rev))
		rc, _, err := hs.h.srv.Archive(t.Context(), hs.caller, gitview.ArchiveQuery{Rev: id, Format: "zip", Folder: "f"})
		var refused *gitview.Refusal
		switch {
		case err == nil:
			kept++
			if cerr := rc.Close(); cerr != nil {
				t.Error(cerr)
			}
		case !errors.Is(err, gitview.ErrTooLarge) || !errors.As(err, &refused) || !strings.Contains(refused.Detail, "clone the repository"):
			t.Errorf("%s: %v", rev, err)
		}
	}
	if kept != 1 {
		t.Errorf("%d of the two versions were archived, want the one that is kept whole", kept)
	}
}
