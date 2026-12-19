package secrets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// maxConfigBytes bounds a store or ceiling file.
const maxConfigBytes = 1 << 20

// ErrConfig is the class of every error of a store or ceiling file. The text after it names the file and the fault and never a value
// the file holds.
var ErrConfig = errors.New("secrets: the configuration is not usable")

// ErrBadRule is a ceiling rule that is incomplete or does not parse.
const ErrBadRule Refusal = "secrets: a ceiling rule needs stores, keys, uses and, for git and registry, destinations"

// storeName is the form of a store's name: the part of a reference before the colon.
var storeName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)

// storeFile is the JSON of a Station's store file.
type storeFile struct {
	Stores []struct {
		Name   string            `json:"name"`
		Kind   string            `json:"kind"`
		Dir    string            `json:"dir"`
		Values map[string]string `json:"values"`
	} `json:"stores"`
}

// ceilingFile is the JSON of a Station's ceiling file.
type ceilingFile struct {
	Rules []struct {
		Stores []string `json:"stores"`
		Keys   []string `json:"keys"`
		Uses   []Use    `json:"uses"`
		Hosts  []string `json:"hosts"`
	} `json:"rules"`
}

// readConfig reads a store or ceiling file once. The file must be a regular file that neither the group nor others can write (and, for
// a file that holds secrets, neither read), owned by uid, the Station's user, or by root, in a directory that neither the group nor
// others can write, and not larger than a megabyte; its JSON must have no field this package does not know. A fault is an ErrConfig
// that names the file and not what it holds.
func readConfig(path string, into any, private bool, uid int) (err error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("%w: %s: cannot be opened", ErrConfig, path)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	f, err := root.Open(filepath.Base(path))
	if err != nil {
		return fmt.Errorf("%w: %s: cannot be opened", ErrConfig, path)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("%w: %s: cannot be examined", ErrConfig, path)
	}
	if err = checkFile(path, info, private, uid); err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil || len(b) > maxConfigBytes {
		return fmt.Errorf("%w: %s: cannot be read or is over 1 MiB", ErrConfig, path)
	}
	defer clear(b)
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err = dec.Decode(into); err != nil {
		return fmt.Errorf("%w: %s: not the expected JSON", ErrConfig, path)
	}
	if _, err = dec.Token(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: %s: text after the JSON", ErrConfig, path)
	}
	return nil
}

// LoadStores reads the Station's store file and opens its readers by name. The file may be read only by its owner. A kind is "file" (dir: a directory of files, one per key)
// or "inline" (values: the secrets themselves, in the file, which is why the file must not be writable by others). Other kinds arrive
// with their readers and are refused until then.
func LoadStores(path string) (map[string]Reader, error) {
	return loadStores(path, os.Getuid())
}

// loadStores is LoadStores for the Station's user uid, which a test can make differ from the owner of its files.
func loadStores(path string, uid int) (map[string]Reader, error) {
	var sf storeFile
	if err := readConfig(path, &sf, true, uid); err != nil {
		return nil, err
	}
	stores := make(map[string]Reader, len(sf.Stores))
	for _, s := range sf.Stores {
		if !storeName.MatchString(s.Name) {
			return nil, fmt.Errorf("%w: %s: a store name is lower-case letters, digits, - and _", ErrConfig, path)
		}
		if _, dup := stores[s.Name]; dup {
			return nil, fmt.Errorf("%w: %s: store %q is listed twice", ErrConfig, path, s.Name)
		}
		switch s.Kind {
		case "file":
			if s.Dir == "" || len(s.Values) != 0 {
				return nil, fmt.Errorf("%w: %s: store %q of kind file needs dir and no values", ErrConfig, path, s.Name)
			}
			stores[s.Name] = FileReader{Dir: s.Dir}
		case "inline":
			if s.Dir != "" || len(s.Values) == 0 {
				return nil, fmt.Errorf("%w: %s: store %q of kind inline needs values and no dir", ErrConfig, path, s.Name)
			}
			stores[s.Name] = InlineReader{Values: s.Values}
		default:
			return nil, fmt.Errorf("%w: %s: store %q has a kind this Station cannot read", ErrConfig, path, s.Name)
		}
	}
	return stores, nil
}

// LoadCeiling reads the Station's ceiling file.
func LoadCeiling(path string) (Ceiling, error) {
	return loadCeiling(path, os.Getuid())
}

// loadCeiling is LoadCeiling for the Station's user uid.
func loadCeiling(path string, uid int) (Ceiling, error) {
	var cf ceilingFile
	if err := readConfig(path, &cf, false, uid); err != nil {
		return Ceiling{}, err
	}
	rules := make([]Rule, 0, len(cf.Rules))
	for _, r := range cf.Rules {
		rules = append(rules, Rule{Stores: r.Stores, Keys: r.Keys, Uses: r.Uses, Hosts: r.Hosts})
	}
	c, err := NewCeiling(rules)
	if err != nil {
		return Ceiling{}, fmt.Errorf("%w: %s: %w", ErrConfig, path, err)
	}
	return c, nil
}

// checkFile refuses a configuration file whose kind, mode, owner or directory could let another user read what it holds or change what
// it says.
func checkFile(path string, info fs.FileInfo, private bool, uid int) error {
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s: not a regular file", ErrConfig, path)
	}
	perm := info.Mode().Perm()
	if perm&0o022 != 0 {
		return fmt.Errorf("%w: %s: writable by the group or others", ErrConfig, path)
	}
	if private && perm&0o077 != 0 {
		return fmt.Errorf("%w: %s: readable by the group or others", ErrConfig, path)
	}
	if owner, known := ownerOf(info); !known || (owner != 0 && int64(owner) != int64(uid)) {
		return fmt.Errorf("%w: %s: not owned by this Station's user or by root", ErrConfig, path)
	}
	if dir, err := os.Stat(filepath.Dir(path)); err != nil || dir.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%w: %s: in a directory the group or others can write", ErrConfig, path)
	}
	return nil
}
