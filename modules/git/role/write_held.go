package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// The pack of a prepared write is answered with it when it is small. A larger one stays here, in the staging directory, and the
// answer names it: a file of MaxUpload would otherwise be held by the server that asks twice over, on its way back and on its way
// here again. It is named for its Organization and repository, so no other can publish it.
const (
	// inlinePack is the largest pack that is answered as it is.
	inlinePack = 1 << 20
	// heldPackAge is how long a held pack that was never published nor abandoned is kept: longer than any request lasts.
	heldPackAge = 10 * time.Minute
	heldPrefix  = "held-"
)

// heldGone is a publication of a pack that is not held any more, as after a restart. Nothing moved, so it is a conflict, which says
// to make the commit again.
func heldGone() error {
	return &gitview.Conflict{Detail: "the Git server does not hold the prepared commit any more, as after a restart. Nothing was written: make it again"}
}

// heldPath is where the pack of an id is held for the caller's repository, or false for what is no id.
func heldPath(c gitview.Caller, id string) (string, bool) {
	u, err := uuid.Parse(id)
	if err != nil {
		return "", false
	}
	return filepath.Join(".staging", heldPrefix+c.Organization.String()+"-"+c.Repository.String()+"-"+u.String()), true
}

// spill keeps what is written in memory up to inlinePack and in a held file beyond it.
type spill struct {
	s    *Storage
	c    gitview.Caller
	buf  bytes.Buffer
	file *os.File
	id   string
}

func (w *spill) Write(p []byte) (int, error) {
	if w.file == nil {
		if w.buf.Len()+len(p) <= inlinePack {
			return w.buf.Write(p)
		}
		w.id = uuid.NewString()
		name, ok := heldPath(w.c, w.id)
		if !ok {
			return 0, heldGone()
		}
		var err error
		if w.file, err = w.s.dirs.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err != nil {
			return 0, fmt.Errorf("role: hold a pack: %w", err)
		}
		if _, err = w.file.Write(w.buf.Bytes()); err != nil {
			return 0, err
		}
		w.buf = bytes.Buffer{}
	}
	return w.file.Write(p)
}

// packOf is the pack of the objects the revisions of in name, and an empty pack for none. It is answered inline or held.
func (w *writer) packOf(ctx context.Context, in string) (pack []byte, held string, err error) {
	who := gitview.Caller{Organization: w.org, Repository: w.repo}
	out := &spill{s: w.s.storage, c: who}
	cut, err := w.executeTo(ctx, out, maxWritePack, in, gitCommand{args: []string{"pack-objects", "--stdout", "--revs", "-q"}, work: w.area})
	if err == nil && cut {
		err = gitview.ErrTooLarge
	}
	if out.file != nil {
		err = errors.Join(err, out.file.Close())
		if err == nil {
			w.s.storage.dropOldHeld(w.s.clock.Now())
			return nil, out.id, nil
		}
		return nil, "", fmt.Errorf("role: hold a pack: %w", errors.Join(err, w.s.storage.dropHeld(who, out.id)))
	}
	if err != nil {
		return nil, "", err
	}
	return out.buf.Bytes(), "", nil
}

// openPack is the pack of a prepared write and its length, and what ends the use of it: a held one is removed then, whatever came
// of the publication.
func (s *Storage) openPack(c gitview.Caller, p gitview.Prepared) (pack io.Reader, size int64, done func(), err error) {
	if p.Held == "" {
		return bytes.NewReader(p.Pack), int64(len(p.Pack)), func() {}, nil
	}
	name, ok := heldPath(c, p.Held)
	if !ok {
		return nil, 0, nil, heldGone()
	}
	f, err := s.dirs.Open(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil, heldGone()
	}
	if err != nil {
		return nil, 0, nil, fmt.Errorf("role: read a held pack: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		return nil, 0, nil, errors.Join(err, f.Close())
	}
	return f, info.Size(), func() {
		// A file that cannot be removed now is removed by its age, or when the server starts.
		if err := errors.Join(f.Close(), s.dropHeld(c, p.Held)); err != nil {
			return
		}
	}, nil
}

// dropHeld removes a held pack. One that is not there is no error.
func (s *Storage) dropHeld(c gitview.Caller, id string) error {
	if id == "" {
		return nil
	}
	name, ok := heldPath(c, id)
	if !ok {
		return nil // no pack has such a name
	}
	return s.dirs.RemoveAll(name)
}

// dropOldHeld removes the held packs that nothing came for. It is tried again with the next one held, and at the next start.
func (s *Storage) dropOldHeld(now time.Time) {
	names, err := s.readDir(".staging", removedScan)
	if err != nil {
		return
	}
	for _, n := range names {
		if !strings.HasPrefix(n, heldPrefix) {
			continue
		}
		if info, err := s.dirs.Stat(filepath.Join(".staging", n)); err == nil && now.Sub(info.ModTime()) > heldPackAge {
			if err := s.dirs.RemoveAll(filepath.Join(".staging", n)); err != nil {
				return
			}
		}
	}
}
