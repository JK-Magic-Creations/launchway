//go:build unix

package sandbox

import (
	"io/fs"
	"path/filepath"
	"syscall"
)

// Left says whether dir holds something Own is for: a file of another user than uid, one with a set-user-id or set-group-id bit, or one
// that cannot be looked at.
func Left(dir string, uid int) bool {
	found := false
	err := filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(st.Uid) != uid || info.Mode()&fs.ModeSymlink == 0 && info.Mode()&(fs.ModeSetuid|fs.ModeSetgid) != 0 {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found || err != nil
}
