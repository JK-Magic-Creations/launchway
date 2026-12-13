// Package filesystem is a blob store on a local (or shared network) directory. Every write goes to a temporary file in the
// same directory first and is renamed into place, so a reader sees a whole file or none, and a write whose length or digest
// is not the declared one leaves nothing. It cannot sign URLs: its bytes go through the process that holds the directory.
package filesystem

import (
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
	"strconv"
	"strings"
	"syscall"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
)

const (
	dirPerm  = 0o750
	filePerm = 0o640

	objectsDir = "objects"
	uploadsDir = "uploads"
	// uploadKeyFile, inside an upload's directory, holds the key the upload is for, so a part can never be completed into
	// another object.
	uploadKeyFile = "key"
	// tmpPrefix starts the name of every temporary file. '~' is not allowed in keys, so a temporary file can never be
	// mistaken for an object.
	tmpPrefix = ".tmp~"
)

// Store keeps objects under a directory:
//
//	<dir>/objects/<key>                 a finished object
//	<dir>/uploads/<uploadID>/key        the key an upload is for
//	<dir>/uploads/<uploadID>/<n>.part   part n of an upload
//
// Several servers may use one Store only if they share the directory (a network filesystem). The store does not enforce
// store.MinPartSize: parts of any size are accepted. Uploads that are abandoned stay under uploads/ until they are aborted.
type Store struct {
	root *os.Root // every access goes through it, so no name can escape the directory
	dir  string
}

// New opens (creating if needed) a store in dir.
func New(dir string) (*Store, error) {
	if dir == "" {
		return nil, errors.New("the filesystem store needs a directory")
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return nil, fmt.Errorf("creating the store directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("opening the store directory: %w", err)
	}
	for _, d := range []string{objectsDir, uploadsDir} {
		if err := root.MkdirAll(d, dirPerm); err != nil {
			return nil, errors.Join(fmt.Errorf("creating %s in the store directory: %w", d, err), root.Close())
		}
	}
	return &Store{dir: dir, root: root}, nil
}

// Kind returns "filesystem".
func (*Store) Kind() string { return "filesystem" }

// Dir returns the directory the store keeps its files in.
func (s *Store) Dir() string { return s.dir }

// Close releases the store's handle on its directory. The store must not be used afterwards.
func (s *Store) Close() error { return s.root.Close() }

// Check writes, reads back and deletes a small probe object.
func (s *Store) Check(ctx context.Context) error {
	id, err := store.RandomHex(16)
	if err != nil {
		return err
	}
	key := store.ProbePrefix + id
	data := []byte("store check " + key + "\n")
	sum := sha256.Sum256(data)
	if perr := s.Put(ctx, key, strings.NewReader(string(data)), int64(len(data)), hex.EncodeToString(sum[:])); perr != nil {
		return fmt.Errorf("writing the probe object: %w", perr)
	}
	r, err := s.Open(ctx, key, 0, -1)
	if err != nil {
		return errors.Join(fmt.Errorf("reading back the probe object: %w", err), s.Delete(ctx, key))
	}
	got, err := io.ReadAll(io.LimitReader(r, int64(len(data))+1))
	err = errors.Join(err, r.Close())
	if err == nil && string(got) != string(data) {
		err = errors.New("the probe object read back with different content")
	}
	if err != nil {
		return errors.Join(fmt.Errorf("checking the probe object: %w", err), s.Delete(ctx, key))
	}
	return s.Delete(ctx, key)
}

// Put writes the object through a temporary file that is checked, synced and renamed into place.
func (s *Store) Put(ctx context.Context, key string, body io.Reader, size int64, sha256hex string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("put: %w", err)
	}
	if err := checkWrite(key, size, sha256hex); err != nil {
		return err
	}
	obj := objectsDir + "/" + key
	if done, err := s.alreadyThere(obj, size, sha256hex); done || err != nil {
		return err
	}
	if err := s.root.MkdirAll(path.Dir(obj), dirPerm); err != nil {
		return fmt.Errorf("creating the directory for the object: %w", err)
	}
	tmpName, err := s.writeTemp(path.Dir(obj), body, size, sha256hex)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(fmt.Errorf("put: %w", err), s.root.Remove(tmpName))
	}
	if err := s.root.Rename(tmpName, obj); err != nil {
		return errors.Join(fmt.Errorf("moving the object into place: %w", err), s.root.Remove(tmpName))
	}
	return s.syncDir(path.Dir(obj))
}

func checkWrite(key string, size int64, sha256hex string) error {
	if err := store.ValidateKey(key); err != nil {
		return err
	}
	return store.CheckDeclared(size, sha256hex)
}

// writeTemp copies body into a new temporary file of dir, checking it against the declared size and digest and syncing it,
// and returns the file's name. Nothing is left behind on an error.
func (s *Store) writeTemp(dir string, body io.Reader, size int64, sha256hex string) (string, error) {
	suffix, err := store.RandomHex(8)
	if err != nil {
		return "", err
	}
	name := dir + "/" + tmpPrefix + suffix
	f, err := s.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return "", fmt.Errorf("creating a temporary file: %w", err)
	}
	_, err = io.Copy(f, store.Verifying(body, size, sha256hex))
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", errors.Join(fmt.Errorf("writing the object: %w", err), s.root.Remove(name))
	}
	return name, nil
}

// alreadyThere reports whether the object exists with the given size and SHA-256 (a write done again). An object that exists with
// other bytes, even of the same size, is store.ErrExists: objects are never overwritten, and the same name and size are no proof
// of the same bytes, so the bytes are read and hashed.
func (s *Store) alreadyThere(obj string, size int64, sha256hex string) (bool, error) {
	fi, err := s.root.Lstat(obj)
	switch {
	case isNotExist(err):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("looking for an existing object: %w", err)
	case !fi.Mode().IsRegular() || fi.Size() != size:
		return false, store.ErrExists
	}
	f, err := s.root.Open(obj)
	if err != nil {
		return false, fmt.Errorf("reading the existing object: %w", err)
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	err = errors.Join(err, f.Close())
	if err != nil {
		return false, fmt.Errorf("reading the existing object: %w", err)
	}
	if hex.EncodeToString(h.Sum(nil)) != sha256hex {
		return false, store.ErrExists
	}
	return true, nil
}

// CreateUpload starts an upload of key. The upload ID is 128 random bits in hex.
func (s *Store) CreateUpload(ctx context.Context, key string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("create upload: %w", err)
	}
	if err := store.ValidateKey(key); err != nil {
		return "", err
	}
	id, err := store.RandomHex(16)
	if err != nil {
		return "", err
	}
	dir := uploadsDir + "/" + id
	if err := s.root.Mkdir(dir, dirPerm); err != nil {
		return "", fmt.Errorf("creating the directory for an upload: %w", err)
	}
	if err := s.writeSmall(dir, uploadKeyFile, []byte(key)); err != nil {
		return "", errors.Join(fmt.Errorf("recording the key of an upload: %w", err), s.root.RemoveAll(dir))
	}
	return id, nil
}

// UploadPart stores part n, replacing any earlier copy of it atomically. The ETag is the hex SHA-256 of the part.
func (s *Store) UploadPart(ctx context.Context, key, uploadID string, n int, body io.Reader, size int64, sha256hex string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("upload part: %w", err)
	}
	if err := store.CheckPartNumber(n); err != nil {
		return "", err
	}
	if err := store.CheckDeclared(size, sha256hex); err != nil {
		return "", err
	}
	if err := s.checkUpload(key, uploadID); err != nil {
		return "", err
	}
	dir := uploadsDir + "/" + uploadID
	tmp, err := s.writeTemp(dir, body, size, sha256hex)
	if err != nil {
		if isNotExist(err) {
			return "", fmt.Errorf("the upload was aborted or completed: %w", store.ErrNotFound)
		}
		return "", err
	}
	if err := s.root.Rename(tmp, dir+"/"+partName(n)); err != nil {
		err = errors.Join(err, s.root.Remove(tmp))
		if isNotExist(err) {
			return "", fmt.Errorf("the upload was aborted or completed: %w", store.ErrNotFound)
		}
		return "", fmt.Errorf("storing part %d: %w", n, err)
	}
	return sha256hex, nil
}

// ListParts lists the parts of an upload, in order.
func (s *Store) ListParts(ctx context.Context, key, uploadID string) ([]store.Part, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("list parts: %w", err)
	}
	if err := s.checkUpload(key, uploadID); err != nil {
		return nil, err
	}
	dir, err := s.root.Open(uploadsDir + "/" + uploadID)
	if err != nil {
		return nil, fmt.Errorf("opening the upload: %w", mapNotExist(err))
	}
	entries, err := dir.ReadDir(store.MaxPartNumber + 8)
	err = errors.Join(err, dir.Close())
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("listing the upload: %w", err)
	}
	var parts []store.Part
	for _, e := range entries {
		n, ok := strings.CutSuffix(e.Name(), ".part")
		num, perr := strconv.Atoi(n)
		if !ok || perr != nil {
			continue
		}
		p, perr := s.partInfo(uploadID, num)
		if perr != nil {
			return nil, perr
		}
		parts = append(parts, p)
	}
	slices.SortFunc(parts, func(a, b store.Part) int { return a.Number - b.Number })
	return parts, nil
}

// partInfo reads one part's size and ETag (the SHA-256 of its bytes, recomputed, so a damaged part is not listed as good).
func (s *Store) partInfo(uploadID string, n int) (store.Part, error) {
	f, err := s.root.Open(uploadsDir + "/" + uploadID + "/" + partName(n))
	if err != nil {
		return store.Part{}, fmt.Errorf("reading part %d: %w", n, mapNotExist(err))
	}
	h := sha256.New()
	size, err := io.Copy(h, f)
	err = errors.Join(err, f.Close())
	if err != nil {
		return store.Part{}, fmt.Errorf("reading part %d: %w", n, err)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	return store.Part{Number: n, Size: size, ETag: sum, SHA256: sum}, nil
}

// CompleteUpload joins the parts, in the order given, into the object. It checks each part against its ETag first. If the
// object is already there (an earlier attempt, or another server, completed the upload) it succeeds, as long as the object's
// size matches the parts when they are still there to compare.
func (s *Store) CompleteUpload(ctx context.Context, key, uploadID string, parts []store.Part) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("complete upload: %w", err)
	}
	if err := store.CheckParts(parts); err != nil {
		return err
	}
	obj := objectsDir + "/" + key
	if err := s.checkUpload(key, uploadID); err != nil {
		if errors.Is(err, store.ErrNotFound) && s.exists(obj) {
			return nil // completed before: the upload is gone, the object is there
		}
		return err
	}
	tmpName, total, sum, err := s.join(ctx, obj, uploadID, parts)
	if errors.Is(err, errCompleted) {
		return nil
	}
	if err != nil {
		return err
	}
	// Another server may have finished the same upload meanwhile; its object has the same content, so keeping it is right.
	if done, aerr := s.alreadyThere(obj, total, sum); done || aerr != nil {
		return errors.Join(aerr, s.root.Remove(tmpName), s.removeUpload(uploadID))
	}
	// The copy may have taken long: the call may have been given up, or the upload aborted (an erasure) meanwhile. Either way the
	// object must not appear now.
	if err := s.stillWanted(ctx, obj, key, uploadID); err != nil {
		rerr := s.root.Remove(tmpName)
		if errors.Is(err, errCompleted) {
			return rerr
		}
		return errors.Join(err, rerr)
	}
	if err := s.root.Rename(tmpName, obj); err != nil {
		return errors.Join(fmt.Errorf("moving the object into place: %w", err), s.root.Remove(tmpName))
	}
	if err := s.syncDir(path.Dir(obj)); err != nil {
		return err
	}
	return s.removeUpload(uploadID)
}

// stillWanted says whether a completion whose parts are joined may move the object into place: its context is live and its upload
// is still there. An upload that is gone because another server completed it is not an error.
func (s *Store) stillWanted(ctx context.Context, obj, key, uploadID string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("complete upload: %w", err)
	}
	if err := s.checkUpload(key, uploadID); err != nil {
		if errors.Is(err, store.ErrNotFound) && s.exists(obj) {
			return errCompleted
		}
		return err
	}
	return nil
}

// join copies the parts, each checked against its ETag, into a temporary file next to the object and returns its name and size.
func (s *Store) join(ctx context.Context, obj, uploadID string, parts []store.Part) (name string, total int64, sum string, err error) {
	if err = s.root.MkdirAll(path.Dir(obj), dirPerm); err != nil {
		return "", 0, "", fmt.Errorf("creating the directory for the object: %w", err)
	}
	suffix, err := store.RandomHex(8)
	if err != nil {
		return "", 0, "", err
	}
	name = path.Dir(obj) + "/" + tmpPrefix + suffix
	tmp, err := s.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return "", 0, "", fmt.Errorf("creating a temporary file: %w", err)
	}
	whole := sha256.New()
	for _, p := range parts {
		if err = ctx.Err(); err != nil {
			break
		}
		var n int64
		n, err = s.copyPart(io.MultiWriter(tmp, whole), uploadID, p)
		total += n
		if err != nil {
			break
		}
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, "", errors.Join(s.partError(obj, uploadID, err), s.root.Remove(name))
	}
	return name, total, hex.EncodeToString(whole.Sum(nil)), nil
}

// copyPart appends part p to w, checking it against p.ETag, and returns its size.
func (s *Store) copyPart(w io.Writer, uploadID string, p store.Part) (int64, error) {
	pf, err := s.root.Open(uploadsDir + "/" + uploadID + "/" + partName(p.Number))
	if err != nil {
		return 0, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), pf)
	err = errors.Join(err, pf.Close())
	if err != nil {
		return 0, fmt.Errorf("copying part %d: %w", p.Number, err)
	}
	if hex.EncodeToString(h.Sum(nil)) != p.ETag {
		return 0, fmt.Errorf("part %d does not match the ETag given for it (the part was uploaded again since, or the ETag is wrong)", p.Number)
	}
	return n, nil
}

// errCompleted says that another attempt completed the upload while this one was joining its parts.
var errCompleted = errors.New("filesystem: the upload was completed by another attempt")

// partError says what is wrong when a part could not be joined: a missing part of an upload that is gone is ErrNotFound.
func (s *Store) partError(obj, uploadID string, err error) error {
	if !isNotExist(err) {
		return err
	}
	if s.exists(obj) {
		return errCompleted
	}
	if !s.exists(uploadsDir + "/" + uploadID) {
		return fmt.Errorf("the upload was aborted: %w", store.ErrNotFound)
	}
	return fmt.Errorf("a part was never uploaded: %w", err)
}

// AbortUpload removes an upload and its parts. An unknown upload is not an error.
func (s *Store) AbortUpload(ctx context.Context, key, uploadID string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("abort upload: %w", err)
	}
	if err := s.checkUpload(key, uploadID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	return s.removeUpload(uploadID)
}

// Open returns a reader of length bytes of the object from offset (length < 0: to the end).
func (s *Store) Open(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	if err := store.ValidateKey(key); err != nil {
		return nil, err
	}
	if offset < 0 {
		return nil, fmt.Errorf("cannot read from negative offset %d", offset)
	}
	file, err := s.root.Open(objectsDir + "/" + key)
	if err != nil {
		return nil, fmt.Errorf("opening the object: %w", mapNotExist(err))
	}
	fi, err := file.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, errors.Join(fmt.Errorf("opening the object: %w", store.ErrNotFound), file.Close())
	}
	size := fi.Size()
	if offset >= size || length == 0 {
		return store.EmptyReader{}, file.Close()
	}
	n := size - offset
	if length >= 0 && length < n {
		n = length
	}
	return &sectionFile{SectionReader: io.NewSectionReader(file, offset, n), file: file}, nil
}

// sectionFile reads a section of an open file and closes the file.
type sectionFile struct {
	*io.SectionReader
	file *os.File
}

func (f *sectionFile) Close() error { return f.file.Close() }

// Stat returns the size of an object.
func (s *Store) Stat(ctx context.Context, key string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("stat: %w", err)
	}
	if err := store.ValidateKey(key); err != nil {
		return 0, err
	}
	fi, err := s.root.Stat(objectsDir + "/" + key)
	if err != nil {
		return 0, fmt.Errorf("looking at the object: %w", mapNotExist(err))
	}
	if !fi.Mode().IsRegular() {
		return 0, store.ErrNotFound
	}
	return fi.Size(), nil
}

// Delete removes an object. A missing object is not an error. Directories left empty are kept: removing them could race
// with a write into them.
func (s *Store) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	if err := store.ValidateKey(key); err != nil {
		return err
	}
	obj := objectsDir + "/" + key
	fi, err := s.root.Lstat(obj)
	switch {
	case isNotExist(err):
		return nil
	case err != nil:
		return fmt.Errorf("looking at the object: %w", err)
	case fi.IsDir():
		return nil // a directory of other objects, not an object
	}
	if err := s.root.Remove(obj); err != nil && !isNotExist(err) {
		return fmt.Errorf("deleting the object: %w", err)
	}
	return nil
}

// checkUpload returns nil if uploadID is a well-formed ID of an upload of key, an error wrapping store.ErrNotFound if there is
// no such upload, and another error otherwise.
func (s *Store) checkUpload(key, uploadID string) error {
	if err := store.ValidateKey(key); err != nil {
		return err
	}
	if !validUploadID(uploadID) {
		return errors.New("not an upload ID of this store (32 lower-case hex digits)")
	}
	b, err := s.root.ReadFile(uploadsDir + "/" + uploadID + "/" + uploadKeyFile)
	if err != nil {
		return fmt.Errorf("reading the upload: %w", mapNotExist(err))
	}
	if string(b) != key {
		return errors.New("the upload is for another object")
	}
	return nil
}

// removeUpload removes an upload's directory.
func (s *Store) removeUpload(uploadID string) error {
	if err := s.root.RemoveAll(uploadsDir + "/" + uploadID); err != nil {
		return fmt.Errorf("removing the upload: %w", err)
	}
	return nil
}

// writeSmall writes data to dir/name through a synced temporary file and a rename, so the name holds the old or the new
// content, never a mix.
func (s *Store) writeSmall(dir, name string, data []byte) error {
	suffix, err := store.RandomHex(8)
	if err != nil {
		return err
	}
	tmpName := dir + "/" + tmpPrefix + suffix
	tmp, err := s.root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = s.root.Rename(tmpName, dir+"/"+name)
	}
	if err != nil {
		return errors.Join(err, s.root.Remove(tmpName))
	}
	return nil
}

// syncDir flushes a directory, so a rename into it survives a crash.
func (s *Store) syncDir(dir string) error {
	d, err := s.root.Open(dir)
	if err != nil {
		return fmt.Errorf("opening the directory to sync it: %w", err)
	}
	err = d.Sync()
	if err != nil && (errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP)) {
		err = nil // some filesystems cannot sync a directory; that is fine
	}
	if err != nil {
		err = fmt.Errorf("writing the directory to disk: %w", err)
	}
	return errors.Join(err, d.Close())
}

func (s *Store) exists(name string) bool {
	_, err := s.root.Lstat(name)
	return err == nil
}

func partName(n int) string { return strconv.Itoa(n) + ".part" }

// validUploadID reports whether id is 32 lower-case hex digits, the form CreateUpload makes.
func validUploadID(id string) bool {
	return len(id) == 32 && store.IsLowerHex(id)
}

// isNotExist reports whether err means a name is missing, including a path running through a file where a directory was
// expected.
func isNotExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// mapNotExist turns a missing name into store.ErrNotFound, and leaves any other error as it is.
func mapNotExist(err error) error {
	if isNotExist(err) {
		return fmt.Errorf("%w: %w", store.ErrNotFound, err)
	}
	return err
}

var _ store.Store = (*Store)(nil)

var (
	_ store.Lister           = (*Store)(nil)
	_ store.TemporaryRemover = (*Store)(nil)
)

// RemoveTemporaries removes at most limit temporary files under the prefix: what a write that stopped half way left beside the
// objects. A write still under way whose temporary file it removes fails when it moves the file into place.
func (s *Store) RemoveTemporaries(ctx context.Context, prefix string, limit int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("remove temporaries: %w", err)
	}
	if limit < 1 || limit > store.MaxPartNumber {
		return 0, fmt.Errorf("a page of %d files is not 1..%d", limit, store.MaxPartNumber)
	}
	if err := store.ValidateKey(strings.TrimSuffix(prefix, "/")); err != nil {
		return 0, err
	}
	var found []string
	root := objectsDir + "/" + strings.TrimSuffix(prefix, "/")
	err := fs.WalkDir(s.root.FS(), root, func(name string, d fs.DirEntry, err error) error {
		switch {
		case err != nil && isNotExist(err):
			return fs.SkipAll
		case err != nil:
			return err
		case len(found) >= limit:
			return fs.SkipAll
		case !d.IsDir() && strings.HasPrefix(d.Name(), tmpPrefix):
			found = append(found, name)
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("finding the temporary files: %w", err)
	}
	for i, name := range found {
		if err := s.root.Remove(name); err != nil && !isNotExist(err) {
			return i, fmt.Errorf("removing a temporary file: %w", err)
		}
	}
	return len(found), nil
}

// List lists the objects whose keys start with prefix, in the order of the keys, after the key given, at most limit of them.
// Directories before the cursor are not walked, so a page costs what it reads and not the size of the store.
func (s *Store) List(ctx context.Context, prefix, after string, limit int) ([]store.Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	if limit < 1 || limit > store.MaxPartNumber {
		return nil, fmt.Errorf("a page of %d objects is not 1..%d", limit, store.MaxPartNumber)
	}
	if prefix != "" {
		if err := store.ValidateKey(strings.TrimSuffix(prefix, "/")); err != nil {
			return nil, err
		}
	}
	w := &lister{prefix: prefix, after: after, limit: limit}
	root := objectsDir + "/" + strings.TrimSuffix(prefix, "/")
	if err := fs.WalkDir(s.root.FS(), root, w.visit); err != nil {
		return nil, fmt.Errorf("listing the objects: %w", err)
	}
	out := w.out
	return out, nil
}

// lister is the state of one listing.
type lister struct {
	prefix, after string
	limit         int
	out           []store.Entry
}

// visit is the walk function of a listing: it skips the directories wholly before the cursor, and collects regular files that are
// not temporary and come after it.
func (l *lister) visit(name string, d fs.DirEntry, err error) error {
	switch {
	case err != nil && isNotExist(err):
		return fs.SkipAll
	case err != nil:
		return err
	case len(l.out) >= l.limit:
		return fs.SkipAll
	}
	key := strings.TrimPrefix(name, objectsDir+"/")
	if d.IsDir() {
		if l.after != "" && key+"/" < l.after && !strings.HasPrefix(l.after, key+"/") {
			return fs.SkipDir
		}
		return nil
	}
	if !d.Type().IsRegular() || strings.HasPrefix(d.Name(), tmpPrefix) || key <= l.after || !strings.HasPrefix(key, l.prefix) {
		return nil
	}
	fi, err := d.Info()
	if err != nil {
		return err
	}
	l.out = append(l.out, store.Entry{Key: key, Size: fi.Size(), ModTime: fi.ModTime()})
	return nil
}
