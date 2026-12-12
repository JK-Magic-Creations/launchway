// Package profile keeps what an Organization says about itself: its display name. The name is the customer's own content, so it
// is sealed under the Organization's key (kernel/crypt) and read back only inside a transaction bound to that Organization. The
// slug, which is how an Organization is named in a URL and in what an operator lists across Organizations, stays in the clear
// in the tenancy part and is not a place for anything private.
package profile

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/profile/internal/profiledb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Err is an error of this package.
type Err string

func (e Err) Error() string { return string(e) }

const (
	// ErrInvalidName means a display name is empty, padded or too long.
	ErrInvalidName Err = "profile: invalid name"
	// ErrNoCrypt means a Profiles made without the key service.
	ErrNoCrypt Err = "profile: a key service is needed"
	// ErrNoName means the Organization has set no name.
	ErrNoName Err = "profile: no name set"
)

// maxName is the longest display name, in characters.
const maxName = 100

// Profiles reads and writes the profiles of Organizations.
type Profiles struct {
	keys *crypt.Service
	col  crypt.Column
}

// New makes Profiles on a key service.
func New(keys *crypt.Service) (*Profiles, error) {
	if keys == nil {
		return nil, ErrNoCrypt
	}
	col, err := crypt.SealedColumn("kernel.organization_profiles", "name_sealed")
	if err != nil {
		return nil, err
	}
	return &Profiles{keys: keys, col: col}, nil
}

// ValidateName says why a display name is refused: it is valid UTF-8 of 1 to 100 characters, with no space of any kind at either
// end.
func ValidateName(name string) error {
	if !utf8.ValidString(name) || name != strings.TrimSpace(name) {
		return fmt.Errorf("%w: valid text with no space at either end", ErrInvalidName)
	}
	if n := utf8.RuneCountInString(name); n < 1 || n > maxName {
		return fmt.Errorf("%w: 1 to %d characters", ErrInvalidName, maxName)
	}
	return nil
}

// SetName sets the Organization's display name, in the transaction given, which must be bound to it. The Organization must have
// its keys (crypt.Service.Provision).
func (p *Profiles) SetName(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, name string) error {
	if err := ValidateName(name); err != nil {
		return err
	}
	org := scope.Organization().ID()
	sealed, err := p.keys.Seal(ctx, tx, scope, p.col, org, []byte(name))
	if err != nil {
		return fmt.Errorf("profile: seal the name: %w", err)
	}
	return profiledb.New(tx).PutName(ctx, profiledb.PutNameParams{OrgID: org, NameSealed: sealed})
}

// Name returns the Organization's display name, or ErrNoName when none was set.
func (p *Profiles) Name(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (string, error) {
	org := scope.Organization().ID()
	rows, err := profiledb.New(tx).FindName(ctx, org)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 || rows[0].IsZero() {
		return "", ErrNoName
	}
	sealed := rows[0]
	text, err := p.keys.Open(ctx, tx, scope, p.col, org, sealed)
	if err != nil {
		return "", fmt.Errorf("profile: open the name: %w", err)
	}
	return string(text), nil
}
