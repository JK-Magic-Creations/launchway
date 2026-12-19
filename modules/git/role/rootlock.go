package role

import (
	"errors"
	"fmt"
	"syscall"
)

// ErrRootVolume is a storage root on a volume that cannot hold the root's lock reliably: a network or user-space file system, where
// a lock can be lost without either process knowing. The root needs a local volume or a block device.
var ErrRootVolume = errors.New("role: the storage root is on a file system that cannot hold its lock reliably; use a local or block volume")

// Magic numbers of the file systems whose locks are not to be trusted (statfs f_type): NFS, SMB and CIFS, FUSE, 9p, Ceph, AFS,
// Lustre, GPFS and the like.
var unreliableFilesystems = map[int64]string{
	0x6969:     "nfs",
	0xFF534D42: "cifs",
	0xFE534D42: "smb2",
	0x65735546: "fuse",
	0x01021997: "9p",
	0x00C36400: "ceph",
	0x5346414F: "afs",
	0x0BD00BD0: "lustre",
	0x47504653: "gpfs",
}

// lockRoot takes the exclusive lock on the storage root directory itself, which lasts until Close or the end of the process. The lock
// is on the directory, not on a file in it: nothing can delete and recreate it under a second process, and a root that is replaced
// is a different directory with its own lock. A root on a file system whose locks cannot be trusted is refused (ErrRootVolume).
func (s *Storage) lockRoot() error {
	f, err := s.dirs.Open(".")
	if err != nil {
		return fmt.Errorf("role: open the storage root to lock it: %w", err)
	}
	if err = s.checkVolume(int(f.Fd())); err != nil {
		return errors.Join(err, f.Close())
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.Join(fmt.Errorf("%w: %s", ErrRootLocked, s.root), f.Close())
	}
	s.lock = f
	return nil
}

// checkVolume refuses a root on one of the file systems that cannot hold a lock reliably.
func (s *Storage) checkVolume(fd int) error {
	typ, err := s.fsType(fd)
	if err != nil {
		return fmt.Errorf("role: look at the file system of the storage root: %w", err)
	}
	if name, bad := unreliableFilesystems[typ]; bad {
		return fmt.Errorf("%w (%s)", ErrRootVolume, name)
	}
	return nil
}

func (s *Storage) fsType(fd int) (int64, error) {
	if s.statfs != nil {
		return s.statfs(fd)
	}
	var st syscall.Statfs_t
	if err := syscall.Fstatfs(fd, &st); err != nil {
		return 0, err
	}
	return int64(st.Type), nil
}
