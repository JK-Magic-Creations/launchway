package kubernetes

import (
	"archive/tar"
	"context"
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
// publishTree. It first sweeps what an earlier copy back that did not finish left beside the workspace: staging directories, and the old
// tree of a publish that stopped between its two renames. When the workspace itself is missing then, that old tree is the workspace's last
// copy, and it is put back.
func stageTree(workspace string) (string, error) {
	if err := sweepTree(workspace); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(workspace), filepath.Base(workspace)+stagedInfix)
	if err != nil {
		return "", fmt.Errorf("kubernetes: a directory for the workspace: %w", err)
	}
	return tmp, nil
}

// The names of the directories a copy back makes beside the workspace: the staging directory, and the old tree set aside by publishTree.
const (
	stagedInfix = ".out-"
	asideInfix  = ".old-"
)

// sweepTree removes the staging and set-aside directories that lie beside workspace. If workspace does not exist and a set-aside tree does,
// the set-aside tree is renamed back to workspace first, as a publish that stopped between its renames has left it the only copy.
func sweepTree(workspace string) error {
	dir, base := filepath.Dir(workspace), filepath.Base(workspace)
	list, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("kubernetes: sweeping beside the workspace: %w", err)
	}
	var asides, staged []string
	for _, d := range list {
		switch {
		case strings.HasPrefix(d.Name(), base+asideInfix):
			asides = append(asides, filepath.Join(dir, d.Name()))
		case strings.HasPrefix(d.Name(), base+stagedInfix):
			staged = append(staged, filepath.Join(dir, d.Name()))
		}
	}
	if _, serr := os.Lstat(workspace); errors.Is(serr, fs.ErrNotExist) && len(asides) > 0 {
		if rerr := os.Rename(asides[0], workspace); rerr != nil {
			return fmt.Errorf("kubernetes: restoring the workspace: %w", rerr)
		}
		asides = asides[1:]
	}
	var errs []error
	for _, p := range append(asides, staged...) {
		errs = append(errs, os.RemoveAll(p))
	}
	return errors.Join(errs...)
}

// publishTree makes the staged tree the workspace, in place of the workspace's old tree. It is called only once the whole copy back has
// succeeded. The old tree is renamed aside, the new one renamed in, and only then the old one removed, so a stop at any point leaves one
// whole tree under a name that stageTree finds again.
func publishTree(staged, workspace string) error {
	aside, err := os.MkdirTemp(filepath.Dir(workspace), filepath.Base(workspace)+asideInfix)
	if err != nil {
		return errors.Join(err, os.RemoveAll(staged))
	}
	// The directory only reserves a unique name for the rename below, which replaces it.
	if err := os.Remove(aside); err != nil {
		return errors.Join(err, os.RemoveAll(staged))
	}
	hadOld := true
	if err := os.Rename(workspace, aside); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return errors.Join(err, os.RemoveAll(staged))
		}
		hadOld = false
	}
	if err := os.Rename(staged, workspace); err != nil {
		if hadOld {
			err = errors.Join(err, os.Rename(aside, workspace))
		}
		return errors.Join(err, os.RemoveAll(staged))
	}
	if hadOld {
		return os.RemoveAll(aside)
	}
	return nil
}

// Bounds of an entry of a copy back, so that a crafted archive cannot make the Station's work grow faster than its size: the bytes of a
// name or of a link's target, and the number of directories in a name.
const (
	maxNameBytes = 4096
	maxNameDepth = 256
)

// checkName refuses an entry whose name or link target is longer than the bounds, or whose name has more path elements than maxNameDepth.
func checkName(h *tar.Header) error {
	if len(h.Name) > maxNameBytes {
		return fmt.Errorf("kubernetes: an entry name is longer than %d bytes", maxNameBytes)
	}
	if len(h.Linkname) > maxNameBytes {
		return fmt.Errorf("kubernetes: a link target is longer than %d bytes", maxNameBytes)
	}
	depth := 0
	for _, part := range strings.Split(h.Name, "/") {
		if part != "" && part != "." {
			depth++
		}
	}
	if depth > maxNameDepth {
		return fmt.Errorf("kubernetes: an entry name is deeper than %d levels", maxNameDepth)
	}
	return nil
}

// checkLinks walks the tree below dir after an extraction and refuses it if any link, followed through any chain of links, leaves it. It is
// the check that decides: the text of a target cannot say where a link leads once other links are in the tree. Each link is statted
// through an os.Root of dir. A link that resolves is kept. An escape is refused, as os.Root refuses every step above its root even where
// the path would come back in, and so is any other failure, a cycle of links included. A link to nothing is kept only when its target has
// no ".." element: one that climbs through a name that is missing now would leave the tree if that name later became a link.
func checkLinks(ctx context.Context, dir string) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	fsys := root.FS()
	return fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if d.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		_, serr := root.Stat(name)
		switch {
		case serr == nil:
			return nil
		case errors.Is(serr, fs.ErrNotExist):
			target, lerr := fs.ReadLink(fsys, name)
			if lerr != nil {
				return lerr
			}
			if hasDotDot(target) {
				return fmt.Errorf("kubernetes: the link %q points at nothing and climbs", name)
			}
			return nil
		default:
			return fmt.Errorf("kubernetes: the link %q leaves the workspace or is not resolvable: %w", name, serr)
		}
	})
}

// extraction is the state of one extraction: the os.Root it writes through, the directories already made or checked, and the number of
// lookups made for them.
type extraction struct {
	root   *os.Root
	known  map[string]struct{}
	lstats int
}

func newExtraction(root *os.Root) *extraction {
	return &extraction{root: root, known: map[string]struct{}{}}
}

// extractTar extracts the tar stream below dir, which exists and is empty. The extraction is made through an os.Root of dir, and stops with
// ErrWorkspaceTooLarge when the stream passes one of the limits: its bytes, the bytes of its files, or its entries. When the stream has
// ended, every link of the tree is checked.
func extractTar(ctx context.Context, dir string, r io.Reader, lim copyLimits) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	if err := newExtraction(root).run(ctx, r, lim); err != nil {
		return err
	}
	return checkLinks(ctx, dir)
}

// run extracts the stream.
func (x *extraction) run(ctx context.Context, r io.Reader, lim copyLimits) error {
	tr := tar.NewReader(&capReader{r: r, max: lim.archive})
	var extracted int64
	entries := 0
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("kubernetes: reading the workspace: %w", err)
		}
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("kubernetes: reading the workspace: %w", err)
		}
		if err := checkName(h); err != nil {
			return err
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
		if err := x.entry(ctx, h, tr); err != nil {
			return err
		}
	}
}

// entry extracts one entry. A name must be a path inside the root, and no entry may be written through a symbolic link: the parents of an
// entry are made as directories, and an existing parent that is a link is an error. A symbolic link must be relative, and must not leave
// the tree by its text, resolved from its own directory; where it leads once all the links are in is checked by checkLinks at the end. A hard
// link is refused.
func (x *extraction) entry(ctx context.Context, h *tar.Header, r io.Reader) error {
	root := x.root
	name := path.Clean(h.Name)
	if name == "." {
		return nil
	}
	if !fs.ValidPath(name) {
		return fmt.Errorf("kubernetes: %q is not a path in the workspace", h.Name)
	}
	if err := x.makeDirs(ctx, path.Dir(name)); err != nil {
		return err
	}
	switch h.Typeflag {
	case tar.TypeDir:
		if err := root.Mkdir(name, h.FileInfo().Mode().Perm()|0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		x.lstats++
		if fi, err := root.Lstat(name); err != nil || !fi.IsDir() {
			return fmt.Errorf("kubernetes: %q is not a directory in the workspace", h.Name)
		}
		x.known[name] = struct{}{}
		return nil
	case tar.TypeReg:
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, h.FileInfo().Mode().Perm()|0o600)
		if err != nil {
			return err
		}
		_, err = io.CopyN(f, r, h.Size)
		return errors.Join(err, f.Close())
	case tar.TypeSymlink:
		if path.IsAbs(h.Linkname) || climbsOut(name, h.Linkname) {
			return fmt.Errorf("kubernetes: the link %q points outside the workspace", h.Name)
		}
		return root.Symlink(h.Linkname, name)
	default:
		return fmt.Errorf("kubernetes: %q is of a type the workspace does not take", h.Name)
	}
}

// climbsOut says whether a link at name, with the target given, leads above the root by its text alone: the target is joined to the link's
// directory and cleaned. Links already in the tree are not read here.
func climbsOut(name, target string) bool {
	t := path.Join(path.Dir(name), target)
	return t == ".." || strings.HasPrefix(t, "../")
}

// hasDotDot says whether a link target has a ".." element.
func hasDotDot(target string) bool {
	for _, part := range strings.Split(target, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

// makeDirs makes the directories of dir below the root, one by one. A part that exists and is not a directory, a symbolic link included, is
// an error: nothing is written through it. A directory that was made or checked in this extraction is not looked up again, so the work for
// the entries below one deep directory does not grow with its depth: nothing in an extraction removes a directory or replaces it, as a
// link or a file cannot be made over a name that is taken.
func (x *extraction) makeDirs(ctx context.Context, dir string) error {
	if dir == "." {
		return nil
	}
	if _, ok := x.known[dir]; ok {
		return nil
	}
	for start := 0; start <= len(dir); {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := len(dir)
		if i := strings.IndexByte(dir[start:], '/'); i >= 0 {
			end = start + i
		}
		cur, part := dir[:end], dir[start:end]
		start = end + 1
		if _, ok := x.known[cur]; ok {
			continue
		}
		x.lstats++
		fi, err := x.root.Lstat(cur)
		switch {
		case err == nil && fi.IsDir():
		case err == nil:
			return fmt.Errorf("kubernetes: %q is not a directory in the workspace", part)
		case errors.Is(err, fs.ErrNotExist):
			if merr := x.root.Mkdir(cur, 0o700); merr != nil {
				return merr
			}
		default:
			return err
		}
		x.known[cur] = struct{}{}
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
