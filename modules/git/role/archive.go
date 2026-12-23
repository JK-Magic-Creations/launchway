package role

import (
	"bytes"
	"context"
	"errors"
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
