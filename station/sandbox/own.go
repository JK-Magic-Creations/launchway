package sandbox

import (
	"errors"
	"io/fs"
	"os"
)

// Own gives every file under dir to the user and group, and takes the set-user-id and set-group-id bits off them, so that what a step
// that ran as root left can be read and removed by the program that made the directory, and is no program somebody else could run as it.
// It follows no link: a link is given away itself, and nothing it points at is touched. It is run after the step's processes have ended.
func Own(dir string, uid, gid int) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	var failed []error
	walked := fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, werr error) error {
		if werr != nil {
			failed = append(failed, werr)
			return nil
		}
		if cerr := root.Lchown(name, uid, gid); cerr != nil {
			failed = append(failed, cerr)
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, ierr := root.Lstat(name)
		if ierr != nil {
			failed = append(failed, ierr)
			return nil
		}
		if info.Mode()&(fs.ModeSetuid|fs.ModeSetgid) != 0 {
			failed = append(failed, root.Chmod(name, info.Mode()&^(fs.ModeSetuid|fs.ModeSetgid)))
		}
		return nil
	})
	return errors.Join(append(failed, walked)...)
}
