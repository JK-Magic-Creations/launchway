package gitimport

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// freeRoom is how many bytes the person may still write under dir, when that can be read.
func freeRoom(dir string) (uint64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil || st.Bsize <= 0 {
		return 0, false
	}
	return st.Bavail * uint64(st.Bsize), true
}

// hold takes the lock of a folder, without waiting: it fails while another holds it. The system lets it go when the process ends.
func hold(dir string) (release func() error, err error) {
	root, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return nil, err
	}
	f, err := root.OpenFile(filepath.Base(dir), os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err = errors.Join(err, root.Close()); err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f.Close, nil
}
