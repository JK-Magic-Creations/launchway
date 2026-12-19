package cli

import (
	"encoding/json"
	"errors"
	"fmt"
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
	if !private(info.Mode()) {
		return fmt.Errorf("%w: %s has mode %o, and must be 0600 (a file) or 0700 (a folder): run chmod", ErrNotPrivate, filepath.Base(path), info.Mode().Perm())
	}
	return nil
}

// load reads the credentials; a missing file is an empty store.
func load(configDir string) (store, error) {
	path, err := storePath(configDir)
	if err != nil {
		return store{}, err
	}
	empty := store{Version: storeVersion, Profiles: map[string]Profile{}}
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
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return store{}, fmt.Errorf("cli: %w", err)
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

// readTokenFile reads a file that holds one token and nothing else, refusing one that is open to the group or to others.
func readTokenFile(path string) (string, error) {
	if err := checkPrivate(path, false); err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return "", fmt.Errorf("cli: %w", err)
	}
	return cleanToken(string(data))
}
