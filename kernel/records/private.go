package records

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/canon"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// SaltBytes is the length of the salt that starts the sealed private fields of an entry. The commitment the entry keeps
// (Row.PrivateCommit) is SHA-256 of the salt and the canonical JSON of the fields, so once the side row is erased the commitment
// says nothing of what it held.
const SaltBytes = 16

// The refusals of OpenPrivate. Each is its own answer, because each means something else to the reader.
var (
	// ErrNoPrivate means the entry has no private fields.
	ErrNoPrivate = errors.New("records: the entry has no private fields")
	// ErrPrivateErased means the entry had private fields and they were erased: the entry keeps its commitment and nothing else.
	ErrPrivateErased = errors.New("records: the private fields of the entry were erased")
	// ErrPrivateUnreadable means the key the fields were sealed with is gone for good: the Organization's keys were destroyed, or
	// the key that wraps them was revoked. The error also matches the key service's own (crypt.ErrDestroyed, crypt.ErrKeyRevoked).
	ErrPrivateUnreadable = errors.New("records: the key the private fields were sealed with is destroyed")
	// ErrPrivateAltered means sealed fields that do not open for this entry, or open to something the entry's commitment does not
	// cover: the side row was changed or moved. It is a fault of the stored data, never of the caller.
	ErrPrivateAltered = errors.New("records: the private fields do not match the entry")
)

// Opener opens a sealed value: the key service (crypt.Service) is one.
type Opener interface {
	Open(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, col crypt.Column, row uuid.UUID, sealed crypt.Sealed) ([]byte, error)
}

// Private is the private fields of one entry, opened.
type Private struct {
	// Subject is whose personal data the fields are, when the writer said; zero otherwise.
	Subject uuid.UUID
	// Fields is the canonical JSON object of the fields.
	Fields []byte
}

// privateColumn is the sealed column of the side rows.
func privateColumn() (crypt.Column, error) {
	return crypt.SealedColumn("kernel.record_private", "fields_sealed")
}

// OpenPrivate opens the private fields of the entry row (as Get read it), in the transaction of the caller, with the key of the
// scope's Organization, and checks them against the entry's commitment. It reads one side row, in the entry's month.
func OpenPrivate(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, opener Opener, row entry.Row) (Private, error) {
	if err := entry.InTransaction(ctx, tx, scope); err != nil {
		return Private{}, err
	}
	if row.OrgID != scope.Organization().ID() {
		return Private{}, entry.ErrWrongOrganization
	}
	if len(row.PrivateCommit) == 0 {
		return Private{}, ErrNoPrivate
	}
	col, err := privateColumn()
	if err != nil {
		return Private{}, err
	}
	side, err := recordsdb.New(tx).GetPrivate(ctx, recordsdb.GetPrivateParams{OrgID: row.OrgID, ID: row.ID, TxnAt: row.TxnAt})
	if tenancy.IsNoRows(err) {
		return Private{}, ErrPrivateErased
	}
	if err != nil {
		return Private{}, err
	}
	plain, err := opener.Open(ctx, tx, scope, col, row.ID, side.FieldsSealed)
	switch {
	case errors.Is(err, crypt.ErrDestroyed) || errors.Is(err, crypt.ErrKeyRevoked):
		return Private{}, worded{word: ErrPrivateUnreadable, cause: err}
	case errors.Is(err, crypt.ErrCannotOpen) || errors.Is(err, crypt.ErrMalformed):
		return Private{}, worded{word: ErrPrivateAltered, cause: err}
	case err != nil:
		return Private{}, err
	}
	defer clear(plain)
	fields, err := committed(plain, row.PrivateCommit)
	if err != nil {
		return Private{}, err
	}
	out := Private{Fields: fields}
	if side.SubjectRef != nil {
		out.Subject = *side.SubjectRef
	}
	return out, nil
}

// committed checks the opened bytes (the salt, then the canonical JSON of the fields) against the commitment, and returns the fields.
func committed(plain, commit []byte) ([]byte, error) {
	sum := sha256.Sum256(plain)
	if len(plain) <= SaltBytes || subtle.ConstantTimeCompare(sum[:], commit) != 1 {
		return nil, ErrPrivateAltered
	}
	fields, err := canon.FromJSON(plain[SaltBytes:])
	if err != nil || !bytes.HasPrefix(fields, []byte("{")) || !bytes.Equal(fields, plain[SaltBytes:]) {
		return nil, fmt.Errorf("%w: the fields are not one canonical object", ErrPrivateAltered)
	}
	return fields, nil
}

// worded is an error of this part that keeps the error of the part beneath it: both match errors.Is.
type worded struct{ word, cause error }

func (w worded) Error() string { return w.word.Error() + ": " + w.cause.Error() }

// Unwrap gives both the word and the cause.
func (w worded) Unwrap() []error { return []error{w.word, w.cause} }
