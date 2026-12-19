package git

import (
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

var (
	// ErrNoCredential is returned for a reference whose value is missing, empty or not one line of text.
	ErrNoCredential = errors.New("git: the credential is missing, empty or not one line of text")
	// ErrShortCredential is returned for a value shorter than the masker's minimum: a shorter value cannot be hidden in git's output.
	ErrShortCredential = errors.New("git: the credential is shorter than four characters, so it cannot be hidden in git's output")
)

const (
	// ErrUnknownStore is returned for a reference whose store is not set up on this Station.
	ErrUnknownStore = secrets.ErrUnknownStore
	// ErrCredentialHost is returned for a credential offered to a host, port and path that are not on the list the credential may be sent
	// to. It is returned before the credential is read.
	ErrCredentialHost = secrets.ErrDestination
)
