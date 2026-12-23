package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// A snapshot of the files of a ref is made by Git into a file of the server's temporary directory and read back from it, so that
// its length is known before the first byte is sent and it is never held in memory. The file has no name once it is open: its room is
// given back when it is closed, however the download ends.

// maxArchiveEntries is the most files and folders a snapshot may hold. The bytes of files do not bound them: a few trees that name
// each other make millions of empty files. What is kept here for one, and by Git for the list of a zip, is some hundreds of bytes.
const maxArchiveEntries = 500_000

// maxArchivePaths is the most their paths may add up to: the list of a zip holds every path whole, and a few trees with long names
// make paths without end.
const maxArchivePaths = 64 << 20

// treeSizes reads a listing of `git ls-tree -r -t -l -z` as it is written, adds up the sizes of its files, and ends the command once
// they are more than max or the files and folders more than maxArchiveEntries.
type treeSizes struct {
	rest       []byte
	total, max int64
	entries    int
	paths      int
	// blobs are the ids of the files, a line each, for what is asked of them afterwards.
	blobs strings.Builder
}

var (
	errTooManyBytes   = errors.New("role: the files are more than a snapshot may hold")
	errTooManyEntries = errors.New("role: the files and folders are more than a snapshot may hold")
)

func (t *treeSizes) Write(p []byte) (int, error) {
	t.rest = append(t.rest, p...)
	done := 0
	for {
		i := bytes.IndexByte(t.rest[done:], 0)
		if i < 0 {
			break
		}
		record := t.rest[done : done+i]
		done += i + 1
		if err := t.entry(record); err != nil {
			return 0, err
		}
	}
	t.rest = append(t.rest[:0], t.rest[done:]...)
	return len(p), nil
}

// entry reads one record: <mode> SP <type> SP <id> SP+ <size> TAB <path>.
func (t *treeSizes) entry(record []byte) error {
	if t.entries++; t.entries > maxArchiveEntries {
		return errTooManyEntries
	}
	head, path, _ := bytes.Cut(record, []byte{'\t'})
	if t.paths += len(path); t.paths > maxArchivePaths {
		return errTooManyEntries
	}
	_, head, _ = bytes.Cut(head, []byte{' '})
	kind, head, _ := bytes.Cut(head, []byte{' '})
	id, size, _ := bytes.Cut(head, []byte{' '})
	if string(kind) != "blob" {
		return nil
	}
	t.blobs.Write(id)
	t.blobs.WriteByte('\n')
	n, err := strconv.ParseInt(string(bytes.TrimSpace(size)), 10, 64)
	if err != nil {
		return err
	}
	if t.total += n; t.total > t.max {
		return errTooManyBytes
	}
	return nil
}

// fileCap writes to a file until it has max bytes, and says in over that there were more: Git, which writes to it, says only that
// it could not write.
type fileCap struct {
	f    *os.File
	left int64
	over bool
}

func (w *fileCap) Write(p []byte) (int, error) {
	if int64(len(p)) > w.left {
		w.over = true
		return 0, errTooManyBytes
	}
	w.left -= int64(len(p))
	return w.f.Write(p)
}

// stream runs one Git command of a read into out, for an answer too long to keep in memory.
func (r reader) stream(ctx context.Context, out io.Writer, args ...string) error {
	var stderr bytes.Buffer
	// Git holds a file it compresses whole in memory below core.bigFileThreshold, which is 512 MiB unless said otherwise.
	cmd := gitCommand{repo: r.path, gitDir: r.path, args: append([]string{"--literal-pathspecs", "-c", "core.bigFileThreshold=32m"}, args...)}
	err := r.s.storage.git.runner.Run(ctx, r.s.storage.git.process(cmd, nil, out, &limitedBuffer{buf: &stderr, max: 4 << 10}))
	if err != nil {
		return &gitFailure{Args: subcommand(args), Stderr: strings.TrimSpace(stderr.String()), Cause: err}
	}
	return nil
}

// Git compresses a file that is stored whole a piece at a time once it is past core.bigFileThreshold, but puts a file that is
// stored as a delta together in memory, its base with it: a 300 MiB file cost 600 MiB.
const (
	// maxDeltaFile is the largest file that may be a delta, or be the base of one, in a ref that is archived.
	maxDeltaFile = 32 << 20
	// maxDeltaDepth is the longest chain of deltas that is followed; Git itself makes none longer than 50.
	maxDeltaDepth = 100
)

func largeDelta() error {
	return &gitview.Refusal{Reason: gitview.ErrTooLarge, Detail: fmt.Sprintf("a file of this ref is stored as a change to another version, and one of the two is larger than %d MiB, "+
		"which is more than the server can put together for an archive: clone the repository with Git instead", maxDeltaFile>>20)}
}

// deltaLines reads the answers of `git cat-file --batch-check=%(deltabase) %(objectsize)` as they are written: of one round of a
// chain of deltas, it keeps the bases of the round after, and ends the command at a file that does not fit.
type deltaLines struct {
	rest  []byte
	depth int
	bases map[string]bool
	next  strings.Builder
}

var errLargeDelta = errors.New("role: a large file is a delta or the base of one")

func (d *deltaLines) Write(p []byte) (int, error) {
	d.rest = append(d.rest, p...)
	done := 0
	for {
		i := bytes.IndexByte(d.rest[done:], '\n')
		if i < 0 {
			break
		}
		base, text, _ := bytes.Cut(d.rest[done:done+i], []byte{' '})
		done += i + 1
		size, err := strconv.ParseInt(string(text), 10, 64)
		if err != nil {
			return 0, errRecord
		}
		delta := len(bytes.Trim(base, "0")) > 0
		// A file stored whole is read a piece at a time, unless a delta is made of it.
		if size > maxDeltaFile && (delta || d.depth > 0) {
			return 0, errLargeDelta
		}
		if delta && !d.bases[string(base)] {
			d.bases[string(base)] = true
			d.next.Write(base)
			d.next.WriteByte('\n')
		}
	}
	d.rest = append(d.rest[:0], d.rest[done:]...)
	return len(p), nil
}

// deltasFit refuses files that Git would have to put together from deltas in more memory than a snapshot may take.
func (r reader) deltasFit(ctx context.Context, ids string) error {
	for depth := 0; ids != ""; depth++ {
		if depth > maxDeltaDepth {
			return largeDelta()
		}
		out := &deltaLines{depth: depth, bases: map[string]bool{}}
		cut, err := r.executeTo(ctx, out, int64(len(ids))*4+1<<10, ids, gitCommand{args: []string{"cat-file", "--buffer", "--batch-check=%(deltabase) %(objectsize)"}})
		switch {
		case errors.Is(err, errLargeDelta):
			return largeDelta()
		case err != nil:
			return err
		case cut:
			return gitview.ErrTooLarge
		}
		ids = out.next.String()
	}
	return nil
}

// Archive gives the files of a ref as a zip or a tar.gz, every path under a folder of the query's name, and its length. More bytes of
// files than MaxArchive is refused before anything is made. The attributes export-ignore and export-subst of the repository are
// followed, as git archive does.
func (s *Server) Archive(ctx context.Context, c gitview.Caller, q gitview.ArchiveQuery) (io.ReadCloser, int64, error) {
	if err := q.Check(); err != nil {
		return nil, 0, err
	}
	leave, ok := s.archives.Enter(c.Organization)
	if !ok {
		return nil, 0, gitview.ErrBusy
	}
	var out *os.File
	var size int64
	err := s.readWithin(ctx, c, s.limits.Browse.ArchiveTotal, func(ctx context.Context, r reader) (err error) {
		commit, err := r.commit(ctx, q.Rev)
		if err != nil {
			return err
		}
		// One snapshot is made at a time, the listing of its files included: what that takes is all the memory there is for it. A
		// snapshot that is made is a file, and how long its download takes holds up no other.
		made, ok := s.making.enter(c.Organization, s.clock.Now())
		if !ok {
			return gitview.ErrBusy
		}
		defer made()
		sizes := &treeSizes{max: r.lim.MaxArchive}
		if err = r.stream(ctx, sizes, "ls-tree", "-r", "-t", "-l", "-z", "--full-tree", "--end-of-options", commit); err != nil {
			if sizes.entries > maxArchiveEntries || sizes.paths > maxArchivePaths {
				return &gitview.Refusal{Reason: gitview.ErrTooLarge, Detail: fmt.Sprintf("this ref holds more than %d files and folders, or their paths add up to more than %d MiB, "+
					"which is more than an archive takes: clone the repository with Git instead", maxArchiveEntries, maxArchivePaths>>20)}
			}
			return archiveError(err, sizes.total > sizes.max)
		}
		if err = r.deltasFit(ctx, sizes.blobs.String()); err != nil {
			return err
		}
		// The temporary file is on the repositories' disk, which must not fill: as much again as the files come to stays free.
		if err = s.storage.roomToRepack(r.s.storage.git.temp, sizes.total); err != nil {
			if errors.Is(err, gitview.ErrMaintainNoRoom) {
				s.log.Warn("an archive is not made: less than twice the size of its files is free on the Git disk")
				return gitview.ErrBusy
			}
			return err
		}
		out, size, err = r.archive(ctx, commit, q)
		return err
	})
	if err != nil {
		leave()
		return nil, 0, err
	}
	return &archiveFile{File: out, leave: leave}, size, nil
}

// archiveFile is the file of an archive, whose place is given back when it is closed.
type archiveFile struct {
	*os.File
	leave func()
}

func (f *archiveFile) Close() error {
	defer f.leave()
	return f.File.Close()
}

func archiveError(err error, over bool) error {
	if over || errors.Is(err, errTooManyBytes) {
		return gitview.ErrTooLarge
	}
	return err
}

// archive writes the snapshot of the commit to a file with no name and gives it back at its beginning.
func (r reader) archive(ctx context.Context, commit string, q gitview.ArchiveQuery) (out *os.File, size int64, err error) {
	f, err := os.CreateTemp(r.s.storage.git.temp, "archive-*")
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		if err != nil {
			if cerr := f.Close(); cerr != nil && !errors.Is(cerr, fs.ErrClosed) {
				err = errors.Join(err, cerr)
			}
		}
	}()
	if err = os.Remove(f.Name()); err != nil {
		return nil, 0, err
	}
	// What is written may be a little more than the files are: names, headers and a format that does not compress.
	w := &fileCap{f: f, left: r.lim.MaxArchive + r.lim.MaxArchive/4 + 1<<20}
	if err = r.stream(ctx, w, "archive", "--format="+q.Format, "--prefix="+q.Folder+"/", commit); err != nil {
		return nil, 0, archiveError(err, w.over)
	}
	if size, err = f.Seek(0, io.SeekCurrent); err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	return f, size, err
}
