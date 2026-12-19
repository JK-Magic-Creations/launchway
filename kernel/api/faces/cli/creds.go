package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// ErrNotPrivate means the credentials file, or the folder that holds it, can be read or changed by someone besides its owner.
var ErrNotPrivate = errors.New("cli: the credentials file or its folder is open to the group or to others")

// ErrNoConfigDir means the program was not told where to keep its files and found no user configuration folder.
var ErrNoConfigDir = errors.New("cli: there is no configuration folder to keep the credentials in")

// Profile is one sign-in: the server, the Organization and the token.
type Profile struct {
	Server       string `json:"server"`
	Organization string `json:"organization"`
	Token        string `json:"token"`
}

// store is the content of credentials.json: one profile for each server and Organization, and the one in use.
type store struct {
	Version  int                `json:"version"`
	Current  string             `json:"current"`
	Profiles map[string]Profile `json:"profiles"`
}

const (
	storeVersion = 1
	storeFile    = "credentials.json"
	storeFolder  = "launchway"
)

// storePath is where the credentials are kept, in the folder the program was given.
func storePath(configDir string) (string, error) {
	if configDir == "" {
		return "", ErrNoConfigDir
	}
	return filepath.Join(configDir, storeFolder, storeFile), nil
}

// private says whether the mode leaves the file or folder to its owner alone.
func private(mode fs.FileMode) bool { return mode.Perm()&0o077 == 0 }

// checkPrivate refuses a file or a folder that is open to the group or to others, and a file that is not a plain file.
func checkPrivate(path string, wantDir bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("cli: %w", err)
	}
	if wantDir != info.IsDir() || info.Mode()&fs.ModeSymlink != 0 || (!wantDir && !info.Mode().IsRegular()) {
		return fmt.Errorf("%w: %s is not a plain file or folder", ErrNotPrivate, filepath.Base(path))
	}
	if !ownedByUser(info, false) {
		return fmt.Errorf("%w: %s does not belong to the user running the command", ErrNotPrivate, filepath.Base(path))
	}
	if !private(info.Mode()) {
		return fmt.Errorf("%w: %s has mode %o, and must be 0600 (a file) or 0700 (a folder): run chmod", ErrNotPrivate, filepath.Base(path), info.Mode().Perm())
	}
	return nil
}

// checkParent refuses a folder that the group or others can write to (unless it is sticky, as /tmp is), since whoever can write there can
// replace what is inside it.
func checkParent(dir string) error {
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("cli: %w", err)
	}
	if info.Mode().Perm()&0o022 != 0 && info.Mode()&fs.ModeSticky == 0 {
		return fmt.Errorf("%w: %s can be written to by the group or by others", ErrNotPrivate, filepath.Base(dir))
	}
	return nil
}

// maxStore is the most the program reads of the credentials file; a file larger than this is refused, not read.
const maxStore = 1 << 20

// errTooLarge means a file held more than the program reads of it.
var errTooLarge = errors.New("cli: the file is larger than the program reads")

// readChecked opens the file once and judges the open descriptor, not the path: what is checked is what is read, so a swap of the path
// between the check and the read changes nothing. The open refuses a symbolic link (the caller resolved a link it accepts before this
// call). A plain file must be a regular file of the user and private; a linked one (linked) a regular file of the user or of root that
// the group and others cannot write. between is a test seam, called after the path was looked at and before it is opened.
func readChecked(path string, linked bool, limit int64, between func()) ([]byte, error) {
	if between != nil {
		between()
	}
	f, err := openNoFollow(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("cli: %w", err)
	}
	data, err := readOpen(f, filepath.Base(path), linked, limit)
	if cerr := f.Close(); err == nil && cerr != nil {
		err = fmt.Errorf("cli: %w", cerr)
	}
	return data, err
}

func readOpen(f *os.File, name string, linked bool, limit int64) ([]byte, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("cli: %w", err)
	}
	switch {
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("%w: %s is not a plain file", ErrNotPrivate, name)
	case linked && (!ownedByUser(info, true) || info.Mode().Perm()&0o022 != 0):
		return nil, fmt.Errorf("%w: the file the link leads to is not a plain file of the user or of root that others cannot write", ErrNotPrivate)
	case !linked && !ownedByUser(info, false):
		return nil, fmt.Errorf("%w: %s does not belong to the user running the command", ErrNotPrivate, name)
	case !linked && !private(info.Mode()):
		return nil, fmt.Errorf("%w: %s has mode %o, and must be 0600: run chmod", ErrNotPrivate, name, info.Mode().Perm())
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("cli: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, errTooLarge
	}
	return data, nil
}

// load reads the credentials; a missing file is an empty store.
func load(configDir string) (store, error) { return loadWith(configDir, nil) }

func loadWith(configDir string, between func()) (store, error) {
	path, err := storePath(configDir)
	if err != nil {
		return store{}, err
	}
	empty := store{Version: storeVersion, Profiles: map[string]Profile{}}
	if err = checkParent(filepath.Dir(filepath.Dir(path))); err != nil {
		return store{}, err
	}
	if _, serr := os.Lstat(filepath.Dir(path)); errors.Is(serr, fs.ErrNotExist) {
		return empty, nil
	}
	if err = checkPrivate(filepath.Dir(path), true); err != nil {
		return store{}, err
	}
	if _, serr := os.Lstat(path); errors.Is(serr, fs.ErrNotExist) {
		return empty, nil
	}
	if err = checkPrivate(path, false); err != nil {
		return store{}, err
	}
	data, err := readChecked(path, false, maxStore, between)
	if err != nil {
		return store{}, err
	}
	var s store
	if err = json.Unmarshal(data, &s); err != nil {
		return store{}, fmt.Errorf("cli: the credentials file is not readable: %w", err)
	}
	if s.Profiles == nil {
		s.Profiles = map[string]Profile{}
	}
	return s, nil
}

// save writes the credentials whole to a new file that only its owner can read, then moves it over the old one, so the file is never seen
// half written or with a wider mode.
func save(configDir string, s store) error {
	path, err := storePath(configDir)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = checkParent(filepath.Dir(dir)); err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cli: %w", err)
	}
	if err = checkPrivate(dir, true); err != nil {
		return err
	}
	s.Version = storeVersion
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("cli: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".credentials-*")
	if err != nil {
		return fmt.Errorf("cli: %w", err)
	}
	name := tmp.Name()
	if err = tmp.Chmod(0o600); err == nil {
		_, err = tmp.Write(append(data, '\n'))
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		if rerr := os.Remove(name); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			err = errors.Join(err, rerr)
		}
		return fmt.Errorf("cli: %w", err)
	}
	return nil
}

// readTokenFile reads a file that holds one token and nothing else. A plain file must be the user's own and closed to the group and to
// others (0600). A symbolic link is followed, since that is how a Kubernetes Secret volume holds its files (the file is a link into a
// folder the kubelet swaps), and the file it leads to must be a plain file that belongs to the user or to root and that the group and
// others cannot write; it may be readable by them, because a Secret volume is mounted with mode 0644 unless defaultMode says otherwise
// (set defaultMode: 0400 so that only the pod's user reads it). A file anyone but its owner can write is always refused.
func readTokenFile(path string) (string, error) { return readTokenFileWith(path, nil) }

func readTokenFileWith(path string, between func()) (string, error) {
	path = filepath.Clean(path)
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("cli: %w", err)
	}
	linked := info.Mode()&fs.ModeSymlink != 0
	if !linked {
		if err = checkPrivate(path, false); err != nil {
			return "", err
		}
	} else if path, err = filepath.EvalSymlinks(path); err != nil {
		return "", fmt.Errorf("cli: the link of the token file leads nowhere: %w", err)
	}
	data, err := readChecked(path, linked, maxToken+2, between)
	if errors.Is(err, errTooLarge) {
		return "", ErrBadToken
	}
	if err != nil {
		return "", err
	}
	return cleanToken(string(data))
}
