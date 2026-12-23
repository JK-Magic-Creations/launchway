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

// treeSizes adds up the sizes of the files of a listing of `git ls-tree -r -l -z` as it is written, and ends the command once they
// are more than max.
type treeSizes struct {
	rest       []byte
	total, max int64
	// blobs are the ids of the files, a line each, for what is asked of them afterwards.
	blobs bytes.Buffer
}

var errTooManyBytes = errors.New("role: the files are more than a snapshot may hold")

func (t *treeSizes) Write(p []byte) (int, error) {
	t.rest = append(t.rest, p...)
	for {
		i := bytes.IndexByte(t.rest, 0)
		if i < 0 {
			return len(p), nil
		}
		// <mode> SP <type> SP <id> SP+ <size> TAB <path>
		head, _, _ := strings.Cut(string(t.rest[:i]), "\t")
		t.rest = t.rest[i+1:]
		if f := strings.Fields(head); len(f) == 4 && f[1] == "blob" {
			t.blobs.WriteString(f[2] + "\n")
			n, err := strconv.ParseInt(f[3], 10, 64)
			if err != nil {
				return 0, err
			}
			if t.total += n; t.total > t.max {
				return 0, errTooManyBytes
			}
		}
	}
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

// deltasFit refuses files that Git would have to put together from deltas in more memory than a snapshot may take.
func (r reader) deltasFit(ctx context.Context, ids []byte) error {
	for depth := 0; len(ids) > 0; depth++ {
		if depth > maxDeltaDepth {
			return largeDelta()
		}
		out, cut, err := r.execute(ctx, int64(len(ids))*4+1<<10, string(ids), gitCommand{args: []string{"cat-file", "--buffer", "--batch-check=%(deltabase) %(objectsize)"}})
		if err != nil {
			return err
		}
		if cut {
			return gitview.ErrTooLarge
		}
		bases := map[string]bool{}
		var next []byte
		for _, line := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
			base, text, _ := strings.Cut(line, " ")
			size, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				return errRecord
			}
			delta := strings.Trim(base, "0") != ""
			// A file stored whole is read a piece at a time, unless a delta is made of it.
			if size > maxDeltaFile && (delta || depth > 0) {
				return largeDelta()
			}
			if delta && !bases[base] {
				bases[base] = true
				next = append(next, base+"\n"...)
			}
		}
		ids = next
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
		sizes := &treeSizes{max: r.lim.MaxArchive}
		if err = r.stream(ctx, sizes, "ls-tree", "-r", "-l", "-z", "--full-tree", "--end-of-options", commit); err != nil {
			return archiveError(err, sizes.total > sizes.max)
		}
		if err = r.deltasFit(ctx, sizes.blobs.Bytes()); err != nil {
			return err
		}
		// One snapshot is made at a time: what Git takes for one is all the memory there is for it. A snapshot that is made is a
		// file, and how long its download takes holds up no other.
		made, ok := s.making.Enter(c.Organization)
		if !ok {
			return gitview.ErrBusy
		}
		defer made()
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
