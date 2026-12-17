package kubernetes

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// tarEntry is one file or directory of a small upload into the pod: a directory, or a file with its contents.
type tarEntry struct {
	name string
	dir  bool
	data []byte
}

// writeEntries writes the entries as a tar stream, owned by the user that extracts them.
func writeEntries(w io.Writer, entries []tarEntry) error {
	tw := tar.NewWriter(w)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(e.data))}
		if e.dir {
			h = &tar.Header{Name: e.name, Typeflag: tar.TypeDir, Mode: 0o700}
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if !e.dir {
			if _, err := tw.Write(e.data); err != nil {
				return err
			}
		}
	}
	return tw.Close()
}

// writeTree writes the tree below dir as a tar stream: directories, regular files and symbolic links. Sockets, devices and pipes are
// not copied. Owners are left out, as the extracting user owns what it extracts. Every read is made through an os.Root of dir, so no
// name, and no link in the tree, leads outside it.
func writeTree(w io.Writer, dir string) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	fsys := root.FS()
	tw := tar.NewWriter(w)
	err = fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if name == "." {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		link := ""
		switch mode := info.Mode(); {
		case mode&fs.ModeSymlink != 0:
			var lerr error
			if link, lerr = fs.ReadLink(fsys, name); lerr != nil {
				return lerr
			}
		case mode.IsDir(), mode.IsRegular():
		default:
			return nil
		}
		h, herr := tar.FileInfoHeader(info, link)
		if herr != nil {
			return herr
		}
		h.Name = name
		h.Uid, h.Gid, h.Uname, h.Gname = 0, 0, "", ""
		if terr := tw.WriteHeader(h); terr != nil {
			return terr
		}
		if info.Mode().IsRegular() {
			f, oerr := root.Open(name)
			if oerr != nil {
				return oerr
			}
			_, cerr := io.Copy(tw, f)
			return errors.Join(cerr, f.Close())
		}
		return nil
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

// copyLimits are the bounds of a copy back: the bytes of the archive, the bytes of its files, and its number of entries.
type copyLimits struct {
	archive   int64
	extracted int64
	entries   int
}

// capReader reads from r, and fails once more than max bytes have been read from it.
type capReader struct {
	r    io.Reader
	max  int64
	read int64
}

func (c *capReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += int64(n)
	if c.read > c.max {
		return n, fmt.Errorf("%w: the archive is more than %d bytes", ErrWorkspaceTooLarge, c.max)
	}
	return n, err
}

// stageTree makes an empty directory beside workspace, for a copy back to be extracted into. The workspace is not touched until
// publishTree.
func stageTree(workspace string) (string, error) {
	tmp, err := os.MkdirTemp(filepath.Dir(workspace), filepath.Base(workspace)+".out-")
	if err != nil {
		return "", fmt.Errorf("kubernetes: a directory for the workspace: %w", err)
	}
	return tmp, nil
}

// publishTree makes the staged tree the workspace, in place of the workspace's old tree. It is called only once the whole copy back has
// succeeded.
func publishTree(staged, workspace string) error {
	if err := os.RemoveAll(workspace); err != nil {
		return errors.Join(err, os.RemoveAll(staged))
	}
	if err := os.Rename(staged, workspace); err != nil {
		return errors.Join(err, os.RemoveAll(staged))
	}
	return nil
}

// extractTar extracts the tar stream below dir, which exists and is empty. The extraction is made through an os.Root of dir, and stops with
// ErrWorkspaceTooLarge when the stream passes one of the limits: its bytes, the bytes of its files, or its entries.
func extractTar(dir string, r io.Reader, lim copyLimits) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	tr := tar.NewReader(&capReader{r: r, max: lim.archive})
	var extracted int64
	entries := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("kubernetes: reading the workspace: %w", err)
		}
		entries++
		if entries > lim.entries {
			return fmt.Errorf("%w: it has more than %d entries", ErrWorkspaceTooLarge, lim.entries)
		}
		if h.Typeflag == tar.TypeReg {
			extracted += h.Size
			if extracted > lim.extracted {
				return fmt.Errorf("%w: its files are more than %d bytes", ErrWorkspaceTooLarge, lim.extracted)
			}
		}
		if err := extractEntry(root, h, tr); err != nil {
			return err
		}
	}
}

// extractEntry extracts one entry below root. A name must be a path inside root, and no entry may be written through a symbolic link: the
// parents of an entry are made as directories, and an existing parent that is a link is an error. A symbolic link must point inside root,
// relative to its own directory, and a hard link is refused.
func extractEntry(root *os.Root, h *tar.Header, r io.Reader) error {
	name := path.Clean(h.Name)
	if name == "." {
		return nil
	}
	if !fs.ValidPath(name) {
		return fmt.Errorf("kubernetes: %q is not a path in the workspace", h.Name)
	}
	if err := makeDirs(root, path.Dir(name)); err != nil {
		return err
	}
	switch h.Typeflag {
	case tar.TypeDir:
		if err := root.Mkdir(name, h.FileInfo().Mode().Perm()|0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		if fi, err := root.Lstat(name); err != nil || !fi.IsDir() {
			return fmt.Errorf("kubernetes: %q is not a directory in the workspace", h.Name)
		}
		return nil
	case tar.TypeReg:
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, h.FileInfo().Mode().Perm()|0o600)
		if err != nil {
			return err
		}
		_, err = io.CopyN(f, r, h.Size)
		return errors.Join(err, f.Close())
	case tar.TypeSymlink:
		// The target is read from the link's directory, as the link will be read. One that leaves the workspace, or is absolute, is refused,
		// so that nothing the Station later reads through a link of the workspace leads out of it.
		if path.IsAbs(h.Linkname) || leavesRoot(name, h.Linkname) {
			return fmt.Errorf("kubernetes: the link %q points outside the workspace", h.Name)
		}
		return root.Symlink(h.Linkname, name)
	default:
		return fmt.Errorf("kubernetes: %q is of a type the workspace does not take", h.Name)
	}
}

// leavesRoot says whether a link at name, with the target given, leaves the workspace: walking the link's directory and then the target, the
// depth below the workspace's root never goes negative.
func leavesRoot(name, target string) bool {
	depth := 0
	for _, part := range strings.Split(path.Dir(name)+"/"+target, "/") {
		switch part {
		case "", ".":
		case "..":
			depth--
			if depth < 0 {
				return true
			}
		default:
			depth++
		}
	}
	return false
}

// makeDirs makes the directories of dir below root, one by one. A part that exists and is not a directory, a symbolic link included, is an
// error: nothing is written through it.
func makeDirs(root *os.Root, dir string) error {
	if dir == "." {
		return nil
	}
	cur := ""
	for _, part := range strings.Split(dir, "/") {
		if cur == "" {
			cur = part
		} else {
			cur = cur + "/" + part
		}
		fi, err := root.Lstat(cur)
		switch {
		case err == nil && fi.IsDir():
		case err == nil:
			return fmt.Errorf("kubernetes: %q is not a directory in the workspace", part)
		case errors.Is(err, fs.ErrNotExist):
			if merr := root.Mkdir(cur, 0o700); merr != nil {
				return merr
			}
		default:
			return err
		}
	}
	return nil
}

// envFile is the file a step's environment is sourced from: each variable exported, its value quoted for the shell. It is what the pod
// receives, so no value goes to the API server.
func envFile(env []string) (string, error) {
	var b strings.Builder
	for _, kv := range env {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || !envName.MatchString(name) {
			return "", fmt.Errorf("%w: an environment entry is not NAME=value", ErrStep)
		}
		fmt.Fprintf(&b, "export %s=%s\n", name, shellQuote(value))
	}
	return b.String(), nil
}

// shellQuote quotes a value for the shell, so that it is read as it is.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
