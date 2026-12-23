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
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/pattern"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// The artifacts of a step: each named set of files the definition lists is packed into one tar file from the step's workspace, sent whole
// to the slot the server declares for it, and listed in the result. The Station reads the workspace through os.Root, so a link that
// leads out of it is never followed, and it takes regular files only. A set it cannot keep is left out and said in the Station's log: it
// never changes the step's outcome.

// The local bounds of an artifact. The server holds its own, the Organization's settings, and keeps nothing past them.
const (
	// DefaultArtifactFiles is the most files one named artifact lists unless the Station is told otherwise.
	DefaultArtifactFiles = 10000
	// DefaultArtifactFileBytes is the most bytes one file of an artifact holds.
	DefaultArtifactFileBytes = 1 << 30
	// DefaultArtifactBytes is the most bytes one named artifact holds, the tar file as packed.
	DefaultArtifactBytes = 1 << 30
	// maxPath is the longest path of a file the artifact lists.
	maxPath = 1024
)

// artifactWork is a named set of files the step keeps.
type artifactWork struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}

// manifestEntry is one file of an artifact: its path in the workspace, its size, the SHA-256 of its content and its mode.
type manifestEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Mode   int    `json:"mode"`
}

// artifactResult is an artifact the Station sent.
type artifactResult struct {
	Name     string          `json:"name"`
	Manifest []manifestEntry `json:"manifest"`
}

// artifactLimits are the bounds the Station holds an artifact to.
type artifactLimits struct {
	files, fileBytes, bytes int64
}

// uploadArtifacts packs and sends each artifact of the step and returns those that were kept; lost is told of each
// other. dir is where the tar files are made.
func uploadArtifacts(ctx context.Context, obj Objects, w agent.Work, workspace, dir string, set []artifactWork, lim artifactLimits, lost func(name string, why error)) []artifactResult {
	var out []artifactResult
	for i, a := range set {
		m, err := packAndSend(ctx, obj, w, workspace, dir, i, a, lim)
		if err != nil {
			lost(a.Name, err)
			continue
		}
		out = append(out, artifactResult{Name: a.Name, Manifest: m})
	}
	return out
}

// slotName is the name of the object the server declares for the artifact at a place in the step's sorted list.
func slotName(i int) string { return fmt.Sprintf("artifact-%d", i+1) }

func packAndSend(ctx context.Context, obj Objects, w agent.Work, workspace, dir string, slot int, a artifactWork, lim artifactLimits) (manifest []manifestEntry, err error) {
	_, err = sendPacked(ctx, obj, w, dir, slotName(slot), "an artifact", func(dst io.Writer) error {
		var perr error
		manifest, perr = pack(workspace, a.Paths, dst, lim)
		return perr
	})
	if err != nil {
		return nil, err
	}
	return manifest, nil
}

// The names of the tar files a Station makes beside the logs, of what it sends and of what it fetched, and of the
// list of tests. Each is removed when it was used.
const (
	packedTar = "packed-*.tar"
	inputTar  = "input-*.tar"
	testsList = "tests-*.jsonl"
)

// removeTars removes these files of an earlier run of the program, which was killed while it used them. A new Station has no directory yet.
func removeTars(dir string) (err error) {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	entries, err := fs.ReadDir(root.FS(), ".")
	for _, e := range entries {
		if leftOver(e.Name()) {
			err = errors.Join(err, root.Remove(e.Name()))
		}
	}
	return err
}

// leftOver says whether a file of the work directory was made from one of the temporary names.
func leftOver(name string) bool {
	return slices.ContainsFunc([]string{packedTar, inputTar, testsList}, func(made string) bool {
		before, after, _ := strings.Cut(made, "*")
		return strings.HasPrefix(name, before) && strings.HasSuffix(name, after)
	})
}

// sendPacked has a tar file made in dir and sends it to the slot of the item with the name, and answers its SHA-256. what is the word for it
// in the Station's log.
func sendPacked(ctx context.Context, obj Objects, w agent.Work, dir, name, what string, fill func(dst io.Writer) error) (sum string, err error) {
	tmp, err := os.CreateTemp(dir, packedTar)
	if err != nil {
		return "", err
	}
	defer func() {
		err = errors.Join(err, tmp.Close(), os.Remove(tmp.Name()))
	}()
	if err = fill(tmp); err != nil {
		return "", err
	}
	return sendWhole(ctx, obj, w, name, what, tmp)
}

// sendWhole sends a file written up to its end as one object of the item, in the parts the server asks for, and answers its SHA-256.
func sendWhole(ctx context.Context, obj Objects, w agent.Work, name, what string, tmp *os.File) (sum string, err error) {
	size, sum, err := rewound(tmp)
	if err != nil {
		return "", err
	}
	partSize, parts, err := startRetried(ctx, obj, w, name, what, size)
	if err != nil {
		return "", err
	}
	buf := make([]byte, partSize)
	for n := 1; n <= parts; n++ {
		got, rerr := io.ReadFull(tmp, buf)
		if rerr != nil && !errors.Is(rerr, io.ErrUnexpectedEOF) && !errors.Is(rerr, io.EOF) {
			return "", rerr
		}
		part := buf[:got]
		send := func(ctx context.Context) error { return obj.UploadObjectPart(ctx, w.Item, name, w.Fence, n, part) }
		if err = retried(ctx, w, what+" to reach the server", send); err != nil {
			return "", err
		}
	}
	commit := func(ctx context.Context) error {
		_, cerr := obj.CommitObject(ctx, w.Item, name, w.Fence, size, sum)
		return cerr
	}
	return sum, retried(ctx, w, what+" to be kept", commit)
}

func startRetried(ctx context.Context, obj Objects, w agent.Work, name, what string, size int64) (partSize int64, parts int, err error) {
	start := func(ctx context.Context) error {
		var serr error
		partSize, parts, serr = obj.StartObject(ctx, w.Item, name, w.Fence, size)
		return serr
	}
	if err = retried(ctx, w, what+" to start", start); errors.Is(err, client.ErrRejected) {
		return 0, 0, fmt.Errorf("%w or the storage of the Organization is used up: %w", errLimit, err)
	} else if err != nil {
		return 0, 0, err
	}
	if partSize < 1 || parts < 1 || int64(parts)*partSize < size {
		return 0, 0, fmt.Errorf("the server's parts do not hold %s", what)
	}
	return partSize, parts, nil
}

// retried makes a call through the item's retry, which sends it again while the server cannot be reached.
func retried(ctx context.Context, w agent.Work, what string, call func(context.Context) error) error {
	if w.Retry == nil {
		return call(ctx)
	}
	return w.Retry(ctx, what, call)
}

// rewound says how long the file is and the SHA-256 of all of it, and puts it back at its start.
func rewound(f *os.File) (int64, string, error) {
	size, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, "", err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return 0, "", err
	}
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return 0, "", err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return 0, "", err
	}
	return size, hex.EncodeToString(h.Sum(nil)), nil
}

// matches says whether a file of the workspace is one of the set: a pattern names the file or a directory above it (a trailing slash on a
// pattern is only for the eye). The patterns are the definition's: * matches within one segment.
func matches(patterns []string, rel string) bool {
	for _, p := range patterns {
		p = strings.TrimSuffix(p, "/")
		for at := rel; at != "." && at != ""; at = path.Dir(at) {
			if pattern.Scope(p, at) {
				return true
			}
		}
	}
	return false
}

var errLimit = errors.New("the files of the set pass a limit")

// pack writes the files of the workspace that the patterns name into a tar file, in the order of their paths, and lists them. The
// workspace is read through os.Root: a symbolic link is not followed and not kept, and what is not a regular file is left out.
func pack(workspace string, patterns []string, dst io.Writer, lim artifactLimits) ([]manifestEntry, error) {
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			err = errors.Join(err, cerr)
		}
	}()
	files, err := filesOf(root, patterns, lim.files)
	if err != nil {
		return nil, err
	}
	tw := tar.NewWriter(dst)
	var total int64
	manifest := make([]manifestEntry, 0, len(files))
	for _, rel := range files {
		e, n, werr := packFile(root, tw, rel, lim)
		if werr != nil {
			return nil, werr
		}
		if total += n + 1024; total > lim.bytes {
			return nil, fmt.Errorf("%w: more than %d bytes", errLimit, lim.bytes)
		}
		manifest = append(manifest, e)
	}
	if err = tw.Close(); err != nil {
		return nil, err
	}
	return manifest, nil
}

// filesOf lists the regular files of a directory that the patterns name, by path. Past the most it gives those it found with errLimit.
func filesOf(root *os.Root, patterns []string, most int64) ([]string, error) {
	var files []string
	err := fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, werr error) error {
		switch {
		case werr != nil:
			return werr
		case d.Type().IsRegular() && matches(patterns, p) && len(p) <= maxPath:
			if int64(len(files)) == most {
				return fmt.Errorf("%w: more than %d files", errLimit, most)
			}
			files = append(files, p)
		}
		return nil
	})
	slices.Sort(files)
	return files, err
}

// packFile writes one regular file to the tar file and says what it was.
func packFile(root *os.Root, tw *tar.Writer, rel string, lim artifactLimits) (_ manifestEntry, n int64, err error) {
	f, err := root.Open(rel)
	if err != nil {
		return manifestEntry{}, 0, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return manifestEntry{}, 0, err
	}
	if !info.Mode().IsRegular() {
		return manifestEntry{}, 0, fmt.Errorf("%s is not a regular file", rel)
	}
	if info.Size() > lim.fileBytes {
		return manifestEntry{}, 0, fmt.Errorf("%w: %s is larger than %d bytes", errLimit, rel, lim.fileBytes)
	}
	mode := int64(info.Mode().Perm())
	if err = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: rel, Size: info.Size(), Mode: mode, ModTime: time.Unix(0, 0), Format: tar.FormatPAX}); err != nil {
		return manifestEntry{}, 0, err
	}
	h := sha256.New()
	copied, err := io.Copy(io.MultiWriter(tw, h), io.LimitReader(f, info.Size()))
	if err != nil {
		return manifestEntry{}, 0, err
	}
	if copied != info.Size() {
		return manifestEntry{}, 0, fmt.Errorf("%s changed while it was read", rel)
	}
	return manifestEntry{Path: rel, Size: copied, SHA256: hex.EncodeToString(h.Sum(nil)), Mode: int(mode)}, copied, nil
}
