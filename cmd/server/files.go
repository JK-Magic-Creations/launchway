package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// The files the program needs at run time, and the directories it keeps things in, are checked as the user the program runs as, which is
// the only user whose reading counts. An image whose file was copied with a mode only root can read (a headers file made 0600 on a
// build host) starts a program that cannot read it: the pod crash-loops with a message that names a path and "permission denied" and
// nothing of why. The start refuses with a sentence that says which file, which user, what the file's mode and owner are and what to
// change, before anything is opened; and the readiness check opens the same files again, so a file that stops being readable (a volume
// remounted with other ownership) makes the pod not ready instead of passing a check that asks only whether the database answers.

// errNeededFile is a file or directory the program needs and cannot use as its own user.
var errNeededFile = errors.New("server: a file the program needs cannot be used by the user it runs as")

// fileUse is what the program does with a needed path.
type fileUse int

const (
	// useRead is a plain file the program reads.
	useRead fileUse = iota
	// useProgram is a file the program runs.
	useProgram
	// useTree is a directory the program reads and lists.
	useTree
	// useRoot is a directory the program reads, writes and enters.
	useRoot
	// useRootMade is a useRoot the program makes itself at its first start (the Git storage root, made 0700 by the storage). It is checked
	// as a useRoot when it exists. When it does not exist, it is accepted if its parent is a directory its user can write and enter, which
	// is all the making needs; nothing is made by the check.
	useRootMade
	// useSecret is a file of a secret: a plain file its user can read. A path that is not one is left to the reading of the secret
	// (readSecret), which names the rule it breaks (a plain file, readable by its owner only).
	useSecret
)

// neededFile is one path the program needs: what it is for, where it is and how it is used.
type neededFile struct {
	what string
	path string
	use  fileUse
}

// neededFiles are the paths this configuration needs at run time. The secret files are checked for being readable only: their other
// rule (owner only) is the start's own (readSecret).
func (a serveArgs) neededFiles() []neededFile {
	files := []neededFile{
		{"the web headers file (-web-headers-file)", a.more.headersFile, useRead},
		{"the built web application (-web-dir)", a.more.webDir, useTree},
		{"the database address file (-database-url-file)", a.dbFile, useSecret},
		{"the erase login's database address file (-erase-database-url-file)", a.eraseFile, useSecret},
		{"the cursor key file (-cursor-key-file)", a.keyFile, useSecret},
		{"the keyring file (-keyring-file)", a.keyringFile, useSecret},
	}
	if a.more.store.dir != "" {
		files = append(files, neededFile{"the blob store directory (-blob-dir)", a.more.store.dir, useRoot})
	}
	if a.more.store.credentialsFile != "" {
		files = append(files, neededFile{"the object store credentials file (-blob-s3-credentials-file)", a.more.store.credentialsFile, useSecret})
	}
	if g := a.more.git; g.listen != "" {
		files = append(files, neededFile{"the Git program (-git-binary)", g.binary, useProgram}, neededFile{"the Git storage root (-git-root)", g.root, useRootMade})
		if g.ssh.hostKeyFile != "" && !g.ssh.generate { // a key made at the start (development) is not there yet
			files = append(files, neededFile{"the SSH host key file (-git-ssh-host-key-file)", g.ssh.hostKeyFile, useRead})
		}
	}
	return files
}

// need is what the use asks of the path: whether it is a directory, and the access (R_OK 4, W_OK 2, X_OK 1) its user must have.
func (f neededFile) need() (dir bool, access uint32) {
	switch f.use {
	case useProgram:
		return false, 0x4 | 0x1
	case useTree:
		return true, 0x4 | 0x1
	case useRoot, useRootMade:
		return true, 0x4 | 0x2 | 0x1
	}
	return false, 0x4
}

// check opens the path as the user the program runs as. It reads no content of a file.
func (f neededFile) check() error {
	if f.path == "" {
		return nil
	}
	path := filepath.Clean(f.path)
	if f.use == useRootMade {
		// The storage refuses a link of any kind at its root, so the start does too (the target is not named: it is not the operator's to learn here).
		if li, err := os.Lstat(path); err == nil && li.Mode()&os.ModeSymlink != 0 {
			return f.refused(path, nil, errors.New("the root is a link, and the storage root must be a real directory"))
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		if f.use == useRootMade && errors.Is(err, fs.ErrNotExist) {
			return f.checkParent(path)
		}
		return f.refused(path, nil, err)
	}
	if f.use == useSecret && !info.Mode().IsRegular() {
		return nil
	}
	dir, access := f.need()
	if dir != info.IsDir() || (!dir && !info.Mode().IsRegular()) {
		return f.refused(path, info, errors.New("it is not what the program uses it as (a directory or a plain file)"))
	}
	if err = syscall.Access(path, access); err != nil {
		return f.refused(path, info, err)
	}
	if err = openAndClose(path, dir); err != nil {
		return f.refused(path, info, err)
	}
	return nil
}

// checkParent is the check of a path the program makes, which is not there: nothing is wrong when its parent is a directory its user can
// write and enter. A path that is there as a link that leads nowhere is refused (making it would fail), and a parent that cannot be used is
// refused with the parent's own path, mode and owner. As with a path that exists, a link to a directory is followed.
func (f neededFile) checkParent(path string) error {
	if _, err := os.Lstat(path); err == nil {
		return f.refused(path, nil, errors.New("it is a link that leads nowhere"))
	}
	parent := filepath.Dir(path)
	made := neededFile{what: "the directory the program makes " + f.what + " in", path: parent, use: useRoot}
	info, err := os.Stat(parent)
	if err != nil {
		return made.refused(parent, nil, err)
	}
	if !info.IsDir() {
		return made.refused(parent, info, errors.New("it is not a directory"))
	}
	if err = syscall.Access(parent, 0x2|0x1); err != nil {
		return made.refused(parent, info, err)
	}
	return nil
}

// openAndClose opens the path, and for a directory lists one name of it, so the check is of what the program does and not only of the mode.
func openAndClose(path string, dir bool) error {
	file, err := os.Open(filepath.Clean(path))
	if err != nil {
		return err
	}
	if dir {
		if _, err = file.Readdirnames(1); errors.Is(err, io.EOF) {
			err = nil
		}
	}
	return errors.Join(err, file.Close())
}

// neededFileError is a needed path that cannot be used: which, by whom, why, and what is wrong with the path. It matches errNeededFile.
type neededFileError struct {
	What, Path string
	UID, GID   int
	// Mode and Owner are the path's, absent (Mode -1) when it could not be read at all.
	Mode  int
	Owner string
	Why   error
}

func (e *neededFileError) Error() string {
	owner := ""
	if e.Mode >= 0 {
		owner = fmt.Sprintf("; it has mode %04o and is owned by uid %s", e.Mode, e.Owner)
	}
	return fmt.Errorf("%w: %s, %s, cannot be used by uid %d gid %d, the user this program runs as: %w%s; make it usable by that user in the image or the volume",
		errNeededFile, e.What, e.Path, e.UID, e.GID, e.Why, owner).Error()
}

func (e *neededFileError) Unwrap() []error { return []error{errNeededFile, e.Why} }

// refused is the error for a path that cannot be used.
func (f neededFile) refused(path string, info os.FileInfo, why error) error {
	e := &neededFileError{What: f.what, Path: path, UID: os.Getuid(), GID: os.Getgid(), Mode: -1, Why: why}
	if info != nil {
		e.Mode, e.Owner = int(info.Mode().Perm()), ownerOf(info)
	}
	return e
}

// ownerOf is the uid of the file's owner, or "unknown".
func ownerOf(info os.FileInfo) string {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return strconv.FormatUint(uint64(st.Uid), 10)
	}
	return "unknown"
}

// checkNeededFiles refuses the start when any needed path cannot be used, naming each.
func checkNeededFiles(files []neededFile) error {
	var errs []error
	for _, f := range files {
		if err := f.check(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// filesReadyCheck is the readiness check of the same paths. A path the program makes at its first start is made by the time the server is
// ready (the storage is open), so readiness checks it as the strict directory it is: a root that vanishes is not ready.
func filesReadyCheck(files []neededFile) api.ReadyCheck {
	strict := make([]neededFile, len(files))
	for i, f := range files {
		if f.use == useRootMade {
			f.use = useRoot
		}
		strict[i] = f
	}
	return api.ReadyCheck{Name: "files", Check: func(context.Context) error { return checkNeededFiles(strict) }}
}

// gitListenReadyCheck is the readiness check that the Git transport's listener accepts a connection, made to the loopback address of its
// port: it sends nothing, so it is no request and no sign-in attempt. A listener on port 0 (a test's) has no known port and gets no check.
func gitListenReadyCheck(listen string) (api.ReadyCheck, bool) {
	_, port, err := net.SplitHostPort(listen)
	if err != nil || port == "" || port == "0" {
		return api.ReadyCheck{}, false
	}
	target := net.JoinHostPort("127.0.0.1", port)
	return api.ReadyCheck{Name: "git-listen", Check: func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		var d net.Dialer
		c, err := d.DialContext(ctx, "tcp", target)
		if err != nil {
			return fmt.Errorf("the Git transport does not answer on %s: %w", target, err)
		}
		return c.Close()
	}}, true
}

// withGitListenReadiness adds the check of the Git transport's listener when the transport is on. A run that only checks (-check)
// starts no listener, so it gets no check.
func withGitListenReadiness(a serveArgs, ready []api.ReadyCheck) []api.ReadyCheck {
	if a.more.git.listen == "" || a.more.check {
		return ready
	}
	if c, ok := gitListenReadyCheck(a.more.git.listen); ok {
		return append(ready, c)
	}
	return ready
}
