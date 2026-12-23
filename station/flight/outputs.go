package flight

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// The files between steps. An output of a step is one file or one directory: this Station packs it into a tar file when the step has ended
// well and sends it to the server like an artifact. A step that needs it finds it at the same path: its Station, this one or another, fetches
// the tar file from the server before the step starts, checks it against the SHA-256 the server holds, and unpacks it into the workspace.
//
// Unlike an artifact it is all or nothing, on both sides: a step that needs the files would do its work with a part of them and not say so.
// Both sides reach the workspace through os.Root, so no name and no link in the files leads out of it.

// outputWork is an output the step hands on: its name, whether it is a file or a directory, and its place in the workspace.
type outputWork struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Path string `json:"path"`
}

// inputWork is an output of a step this one needs, as the server keeps it.
type inputWork struct {
	ID     string `json:"id"`
	Step   string `json:"step"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Path   string `json:"path"`
	Files  int64  `json:"files"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// outputResult is an output the Station sent: how many files and links it holds, and the SHA-256 of the tar file.
type outputResult struct {
	Name   string `json:"name"`
	Files  int64  `json:"files"`
	SHA256 string `json:"sha256"`
}

const (
	outputDirectory = "directory"
	// inputPart is how much of an input one request reads, so that a connection that breaks costs no more than that.
	inputPart = 8 << 20
)

var (
	errNoOutput = errors.New("the step did not write it")
	errUnfit    = errors.New("it cannot be handed on")
)

// unfit is an errUnfit about one file. A step chooses the names of its files, and a name can hold a secret: the Station that ran the step masks
// it, and another one, which does not know that secret, leaves the name out (nameless).
type unfit struct{ why, name string }

func (e unfit) Error() string { return errUnfit.Error() + ": " + fmt.Sprintf(e.why, e.name) }

func (unfit) Is(target error) bool { return target == errUnfit }

// nameless is an error about files without the names of them: what went wrong is said, and not with which file.
func nameless(err error) error {
	if u := (unfit{}); errors.As(err, &u) {
		return unfit{u.why, "(its name is left out)"}
	}
	if p := (*fs.PathError)(nil); errors.As(err, &p) {
		return fmt.Errorf("%s: %w", p.Op, p.Err)
	}
	if l := (*os.LinkError)(nil); errors.As(err, &l) {
		return fmt.Errorf("%s: %w", l.Op, l.Err)
	}
	return err
}

// outputSlot is the name of the object the server declares for the output at a place in the step's sorted list.
func outputSlot(i int) string { return fmt.Sprintf("output-%d", i+1) }

// sendOutputs packs and sends every output of a step that ended well. The first that cannot be handed on ends it: the answer is then the code
// the step fails with, the output, and why.
func sendOutputs(ctx context.Context, obj Objects, w agent.Work, workspace, dir string, set []outputWork, lim artifactLimits) (sent []outputResult, code, failed string, why error) {
	for i, o := range set {
		var files int64
		sum, err := sendPacked(ctx, obj, w, dir, outputSlot(i), "an output", func(dst io.Writer) error {
			var perr error
			files, perr = packOutput(workspace, o, dst, lim)
			return perr
		})
		if err != nil {
			return nil, outputCode(err), o.Name, err
		}
		sent = append(sent, outputResult{Name: o.Name, Files: files, SHA256: sum})
	}
	return sent, "", "", nil
}

// outputCode is the code of a step whose output could not be handed on.
func outputCode(err error) string {
	switch {
	case errors.Is(err, errNoOutput):
		return stepOutputMissing
	case errors.Is(err, errUnfit):
		return stepOutputUnusable
	case errors.Is(err, errLimit):
		return stepOutputTooLarge
	}
	return stepOutputNotKept
}

// packer writes an output into a tar file.
type packer struct {
	root         *os.Root
	tw           *tar.Writer
	out          outputWork
	lim          artifactLimits
	files, bytes int64
}

// packOutput writes the output into a tar file, under the names it has in the workspace, and says how many files and links it holds.
func packOutput(workspace string, o outputWork, dst io.Writer, lim artifactLimits) (_ int64, err error) {
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	if err = noLinkIn(root, path.Dir(o.Path)); err != nil {
		return 0, err
	}
	info, err := root.Lstat(o.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return 0, fmt.Errorf("%w: there is nothing at %s", errNoOutput, o.Path)
	case err != nil:
		return 0, fmt.Errorf("%w: %w", errUnfit, err)
	case o.Type == outputDirectory && !info.IsDir():
		return 0, fmt.Errorf("%w: %s is not a directory", errNoOutput, o.Path)
	case o.Type != outputDirectory && !info.Mode().IsRegular():
		return 0, fmt.Errorf("%w: %s is not a file", errNoOutput, o.Path)
	}
	p := &packer{root: root, tw: tar.NewWriter(dst), out: o, lim: lim}
	if err = fs.WalkDir(root.FS(), o.Path, p.add); err != nil {
		return 0, err
	}
	return p.files, p.tw.Close()
}

// add writes one entry of the output. What is not a file, a directory or a link that stays in the output is refused, not left out: the step
// that needs the output would miss it.
func (p *packer) add(name string, d fs.DirEntry, werr error) error {
	if werr != nil {
		return fmt.Errorf("%w: %w", errUnfit, werr)
	}
	info, err := d.Info()
	if err != nil {
		return err
	}
	if len(name) > maxPath {
		return fmt.Errorf("%w: a path in it is longer than %d bytes", errUnfit, maxPath)
	}
	h := &tar.Header{Name: name, Mode: int64(info.Mode().Perm()), ModTime: info.ModTime(), Format: tar.FormatPAX}
	switch {
	case info.IsDir():
		h.Typeflag, h.Name = tar.TypeDir, name+"/"
		return p.write(h, nil)
	case info.Mode()&fs.ModeSymlink != 0:
		if h.Linkname, err = p.root.Readlink(name); err != nil {
			return err
		}
		h.Typeflag = tar.TypeSymlink
		if !linkStays(p.out.Path, name, h.Linkname) {
			return unfit{"the link %s leads out of it", name}
		}
		return p.write(h, nil)
	case info.Mode().IsRegular():
		return p.file(name, h)
	}
	return unfit{"%s is neither a file nor a directory", name}
}

func (p *packer) file(name string, h *tar.Header) (err error) {
	f, err := p.root.Open(name)
	if err != nil {
		return fmt.Errorf("%w: %w", errUnfit, err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return unfit{"%s is not a file any more", name}
	}
	if info.Size() > p.lim.fileBytes {
		return fmt.Errorf("%w: %s is larger than %d bytes", errLimit, name, p.lim.fileBytes)
	}
	h.Typeflag, h.Size = tar.TypeReg, info.Size()
	return p.write(h, f)
}

// write puts an entry into the tar file and holds the output to its limits.
func (p *packer) write(h *tar.Header, body io.Reader) error {
	if h.Typeflag != tar.TypeDir {
		p.files++
	}
	if p.files > p.lim.files {
		return fmt.Errorf("%w: more than %d files", errLimit, p.lim.files)
	}
	if p.bytes += h.Size + 1024; p.bytes > p.lim.bytes {
		return fmt.Errorf("%w: more than %d bytes", errLimit, p.lim.bytes)
	}
	if err := p.tw.WriteHeader(h); err != nil {
		return err
	}
	if body == nil {
		return nil
	}
	n, err := io.Copy(p.tw, io.LimitReader(body, h.Size))
	if err == nil && n != h.Size {
		return unfit{"%s changed while it was read", h.Name}
	}
	return err
}

// linkStays says whether a link at name, inside the output at base, names a place inside the output.
func linkStays(base, name, target string) bool {
	if target == "" || path.IsAbs(target) || strings.ContainsRune(target, 0) {
		return false
	}
	return inside(base, path.Join(path.Dir(name), target))
}

// inside says whether a clean path is base or below it.
func inside(base, name string) bool { return name == base || strings.HasPrefix(name, base+"/") }

// noLinkIn refuses a directory that is reached through a link, or is one: what is written there would land in another place than its name says,
// such as the .git of the checkout, where Git runs what it finds. A directory that is not there yet is none.
func noLinkIn(root *os.Root, dir string) error {
	at := ""
	for _, part := range strings.Split(dir, "/") {
		at = path.Join(at, part)
		info, err := root.Lstat(at)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return fmt.Errorf("%w: %w", errUnfit, err)
		case info.Mode()&fs.ModeSymlink != 0:
			return unfit{"%s, on the way to it, is a link", at}
		}
	}
	return nil
}

// placeInputs fetches each output the step needs and puts it into the workspace. The step does not run without all of them.
func placeInputs(ctx context.Context, c Caller, w agent.Work, workspace, dir string, set []inputWork) error {
	for _, in := range set {
		if err := placeInput(ctx, c, w, workspace, dir, in); err != nil {
			return fmt.Errorf("the output %q of the step %q: %w", in.Name, in.Step, err)
		}
	}
	return nil
}

func placeInput(ctx context.Context, c Caller, w agent.Work, workspace, dir string, in inputWork) (err error) {
	if in.Bytes < 1 || in.Bytes > DefaultArtifactBytes || !validRelative(in.Path) || inside(".git", in.Path) {
		return errors.New("the server's word on it is not one that can be used")
	}
	if err = os.MkdirAll(dir, 0o700); err != nil { // a Station's first step finds no directory of logs yet
		return err
	}
	tmp, err := os.CreateTemp(dir, inputTar)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tmp.Close(), os.Remove(tmp.Name())) }()
	if err = fetchInput(ctx, c, w, in, tmp); err != nil {
		return err
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return nameless(unpackInput(root, in, tmp))
}

// fetchInput reads the tar file in parts, each asked for again while the server cannot be reached, and checks the whole against its SHA-256.
func fetchInput(ctx context.Context, c Caller, w agent.Work, in inputWork, dst io.Writer) error {
	tail := "/flight-work/" + w.Item.String() + "/inputs/" + url.PathEscape(in.ID)
	h := sha256.New()
	for at := int64(0); at < in.Bytes; {
		want := min(inputPart, in.Bytes-at)
		var part []byte
		if err := retried(ctx, w, "the files of a step before to be read", func(ctx context.Context) error {
			var rerr error
			part, rerr = c.ModulePart(ctx, tail, w.Fence, at, want)
			return rerr
		}); err != nil {
			return err
		}
		if int64(len(part)) != want {
			return fmt.Errorf("the server gave %d bytes where %d were asked for", len(part), want)
		}
		if _, err := io.MultiWriter(dst, h).Write(part); err != nil {
			return err
		}
		at += want
	}
	if hex.EncodeToString(h.Sum(nil)) != in.SHA256 {
		return errors.New("what arrived is not what was stored: its SHA-256 is another")
	}
	return nil
}

// unpackInput writes the files of the tar file into the workspace, in the place of what is there. Nothing is written outside the input's own
// path, a link is made only when it stays inside it, and there are no more files and bytes than the server said.
func unpackInput(root *os.Root, in inputWork, src io.Reader) error {
	if err := noLinkIn(root, path.Dir(in.Path)); err != nil {
		return err
	}
	if err := root.RemoveAll(in.Path); err != nil {
		return err
	}
	if err := root.MkdirAll(path.Dir(in.Path), 0o755); err != nil {
		return err
	}
	tr := tar.NewReader(src)
	var files, bytes int64
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(h.Name, "/")
		if !validRelative(name) || !inside(in.Path, name) {
			return fmt.Errorf("%w: a file in it has a name outside %s", errUnfit, in.Path)
		}
		if h.Typeflag != tar.TypeDir {
			files++
		}
		if bytes += h.Size; files > in.Files || h.Size < 0 || bytes > in.Bytes {
			return fmt.Errorf("%w: it holds more than was said of it", errUnfit)
		}
		if err = unpackEntry(root, in.Path, name, h, tr); err != nil {
			return err
		}
	}
}

func unpackEntry(root *os.Root, base, name string, h *tar.Header, body io.Reader) error {
	dir := path.Dir(name)
	if h.Typeflag == tar.TypeDir {
		dir = name
	}
	if err := noLinkIn(root, dir); err != nil {
		return err
	}
	if err := root.MkdirAll(path.Dir(name), 0o755); err != nil { // a tar file need not name the directories its files are in
		return err
	}
	mode := h.FileInfo().Mode().Perm()
	switch h.Typeflag {
	case tar.TypeDir:
		if err := root.MkdirAll(name, 0o755); err != nil {
			return err
		}
		return root.Chmod(name, mode|0o700)
	case tar.TypeSymlink:
		if !linkStays(base, name, h.Linkname) {
			return unfit{"the link %s leads out of it", name}
		}
		return root.Symlink(h.Linkname, name)
	case tar.TypeReg:
		return unpackFile(root, name, mode, h, body)
	}
	return unfit{"%s is neither a file nor a directory", name}
}

// unpackFile writes one new file. The umask may take bits of its mode away, and the step may run as another user, so the mode is set again.
func unpackFile(root *os.Root, name string, mode fs.FileMode, h *tar.Header, body io.Reader) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(body, h.Size))
	if err = errors.Join(err, f.Chmod(mode|0o600), f.Close()); err != nil {
		return err
	}
	return root.Chtimes(name, h.ModTime, h.ModTime)
}

// validRelative says whether a path is a clean one, relative to the directory it is in, that stays inside it.
func validRelative(p string) bool {
	return p != "." && path.Clean(p) == p && filepath.IsLocal(p) && !strings.ContainsAny(p, "\x00\\") && len(p) <= maxPath
}
