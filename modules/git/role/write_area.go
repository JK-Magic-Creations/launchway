package role

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// workArea is a private directory, under the storage's staging directory, in which a commit is put together: a place for its new objects
// and an index. Git is given it as the place to write, with the repository's own objects to read, so nothing of the commit is in the
// repository until its pack is received as a push. It is removed when the pack is made, and the sweep at the start of the server removes
// one a crash left.
type workArea struct {
	s   *Storage
	rel string
	dir string
	// by and when are the author and the committer of the commit and its time.
	by   gitview.Person
	when time.Time
	// author, when set, is who the next commit is written down as being by, when that is another than who makes it.
	author *signed
}

// newWorkArea makes the directory.
func (s *Storage) newWorkArea(w gitview.Write) (*workArea, error) {
	if err := s.checkRoots(); err != nil {
		return nil, err
	}
	rel := filepath.Join(".staging", "write-"+uuid.NewString())
	a := &workArea{s: s, rel: rel, dir: filepath.Join(s.root, rel), by: w.By, when: w.When}
	if err := s.dirs.MkdirAll(filepath.Join(rel, "objects"), 0o700); err != nil {
		return nil, errors.Join(fmt.Errorf("role: make a place for a commit: %w", err), a.remove())
	}
	return a, nil
}

func (a *workArea) remove() error { return a.s.dirs.RemoveAll(a.rel) }

// put writes a file's content into the directory and returns its absolute path. The content must be exactly size bytes long.
func (a *workArea) put(n int, content io.Reader, size int64) (string, error) {
	name := "text-" + strconv.Itoa(n)
	f, err := a.s.dirs.OpenFile(filepath.Join(a.rel, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("role: hold the text of a file: %w", err)
	}
	got, err := io.Copy(f, io.LimitReader(content, size+1))
	if err == nil && got != size {
		err = fmt.Errorf("it is %d bytes long and was to be %d", got, size)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return "", fmt.Errorf("role: hold the text of a file: %w", err)
	}
	return filepath.Join(a.dir, name), nil
}

// environment is what Git is told of the directory: where new objects go, where the repository's are read, the index, and who the commit
// is by.
func (a *workArea) environment(repo string) []string {
	date := strconv.FormatInt(a.when.Unix(), 10) + " +0000"
	author := signed{by: a.by, date: date}
	if a.author != nil {
		author = *a.author
	}
	return []string{
		"GIT_OBJECT_DIRECTORY=" + filepath.Join(a.dir, "objects"),
		"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + quoteAlternate(filepath.Join(repo, "objects")),
		"GIT_INDEX_FILE=" + filepath.Join(a.dir, "index"),
		"GIT_AUTHOR_NAME=" + author.by.Name, "GIT_AUTHOR_EMAIL=" + author.by.Address, "GIT_AUTHOR_DATE=" + author.date,
		"GIT_COMMITTER_NAME=" + a.by.Name, "GIT_COMMITTER_EMAIL=" + a.by.Address, "GIT_COMMITTER_DATE=" + date,
	}
}

// quoteAlternate writes a path for Git's list of object directories, which is split at colons unless a path is quoted.
func quoteAlternate(p string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(p) + `"`
}
