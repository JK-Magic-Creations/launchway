package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var (
	// ErrNoCredential is returned for a reference whose value is missing, empty or not one line of text.
	ErrNoCredential = errors.New("git: the credential is missing, empty or not one line of text")
	// ErrShortCredential is returned for a value shorter than the masker's minimum: a shorter value cannot be hidden in git's output.
	ErrShortCredential = errors.New("git: the credential is shorter than four characters, so it cannot be hidden in git's output")
	// ErrUnknownStore is returned for a reference whose scheme has no resolver in this Station's configuration.
	ErrUnknownStore = errors.New("git: the credential's store is not set up on this Station")
	// ErrCredentialHost is returned for a credential offered to a host and port that are not on the list the credential may be sent to.
	// It is returned before the credential is read.
	ErrCredentialHost = errors.New("git: the credential may not be sent to that host and port")
)

// Resolver returns the value of a credential given the name that follows its scheme. An error never contains the value.
//
// Hosts returns where the credential may be sent, each entry "host" (port 443), "host:port", or either followed by a path prefix of
// one or more segments ("github.com/acme", "git.example.com:8443/team/app"). A prefix limits the credential to addresses whose path
// is the prefix or is under it at a segment boundary. A credential with no entry is sent nowhere. The Station checks the list before
// it calls Resolve, so a value is never read for an address that is not on it.
type Resolver interface {
	Resolve(ctx context.Context, name string) (string, error)
	Hosts(ctx context.Context, name string) ([]string, error)
}

// FileStore reads credentials from files in Dir: the name is a file name relative to Dir, and one trailing line break is removed.
// os.Root refuses any path that leads outside Dir, a symbolic link included.
// Allowed maps a name to the hosts it may be sent to (see Resolver.Hosts).
type FileStore struct {
	Dir     string
	Allowed map[string][]string
}

// Hosts returns the hosts the named credential may be sent to.
func (f FileStore) Hosts(_ context.Context, name string) ([]string, error) {
	return f.Allowed[name], nil
}

// Resolve returns the contents of the named file. A root that cannot be closed is an error: it holds no write, but a failed close is
// still a failure of the read.
func (f FileStore) Resolve(_ context.Context, name string) (value string, err error) {
	if !filepath.IsLocal(name) {
		return "", fmt.Errorf("%w: %q is not a relative file name", ErrNoCredential, name)
	}
	root, err := os.OpenRoot(f.Dir)
	if err != nil {
		return "", fmt.Errorf("git: opening the credential directory: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	b, err := root.ReadFile(name)
	if err != nil {
		return "", fmt.Errorf("git: reading the credential file %q: %w", name, err)
	}
	return strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r"), nil
}

// InlineStore holds credentials that the Station's typed settings gave it: the value is in the Station's own configuration. Allowed
// maps a name to the hosts it may be sent to (see Resolver.Hosts).
type InlineStore struct {
	Values  map[string]string
	Allowed map[string][]string
}

// Hosts returns the hosts the named credential may be sent to. A name the store does not hold is an error.
func (s InlineStore) Hosts(_ context.Context, name string) ([]string, error) {
	if _, ok := s.Values[name]; !ok {
		return nil, fmt.Errorf("%w: no inline credential %q", ErrNoCredential, name)
	}
	return s.Allowed[name], nil
}

// Resolve returns the value given for the name.
func (s InlineStore) Resolve(_ context.Context, name string) (string, error) {
	v, ok := s.Values[name]
	if !ok {
		return "", fmt.Errorf("%w: no inline credential %q", ErrNoCredential, name)
	}
	return v, nil
}
