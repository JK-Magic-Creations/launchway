// Package crypt is the kernel part for data at rest: envelope encryption of the values the platform stores, one data key
// for each Organization, wrapped by a key service the operator (or, later, the customer) controls.
//
// A value is sealed with Service.Seal into a Sealed, the one type a column of class secret, personal or customer-content
// may hold (docs/classification.md). A Sealed is bound to the Organization, the table, the column and the row it was made
// for: copied anywhere else it does not open. Keys never leave this package unwrapped, and no key or plaintext is written to
// an error or a log line. The formats, the guarantees a KeyProvider must give and the limits are in docs/crypt.md.
package crypt

// Err is an error of this part. Match it with errors.Is; the text is for people and carries no key and no plaintext.
type Err string

// Error is the text of the error.
func (e Err) Error() string { return string(e) }

// The errors a caller can meet.
const (
	// ErrMalformed means bytes that are not an envelope of a format this build reads.
	ErrMalformed Err = "crypt: the bytes are not a sealed value"
	// ErrCannotOpen means a sealed value that does not open: it was changed, or it belongs to another Organization, table,
	// column or row, or its key is not the one it was made with. The cause is not told apart on purpose.
	ErrCannotOpen Err = "crypt: the sealed value does not open for this Organization, table, column and row"
	// ErrTooLarge means a value longer than MaxPlaintext: bytes of that size belong in a blob store.
	ErrTooLarge Err = "crypt: the value is too large to seal in a column"
	// ErrNoKey means the Organization has no key of the version asked for, or none at all: provision one first.
	ErrNoKey Err = "crypt: the Organization has no such key"
	// ErrTooManyKeys means a store holds more keys than MaxKeys: a list of them would be cut off, so none is given.
	ErrTooManyKeys Err = "crypt: more keys are stored than a list holds"
	// ErrDestroyed means the Organization's keys were destroyed (crypto-shred): what was sealed with them can never be read.
	ErrDestroyed Err = "crypt: the Organization's keys were destroyed"
	// ErrInvalid means an argument the part refuses: a malformed table or column name, a nil identifier, a value that is empty
	// where one is needed.
	ErrInvalid Err = "crypt: invalid argument"
	// ErrKeyUnavailable means the key service could not be reached or refused for now; trying again later may work.
	ErrKeyUnavailable Err = "crypt: the key service is unavailable"
	// ErrKeyRevoked means the key service will never unwrap with this key reference again (the operator or the customer
	// revoked or destroyed the key-encryption key): the data it protects is unreadable.
	ErrKeyRevoked Err = "crypt: the key-encryption key was revoked or destroyed"
	// ErrUnknownRef means a key reference the provider does not hold.
	ErrUnknownRef Err = "crypt: the key reference is not known to the key service"
	// ErrConflict means another caller changed the Organization's keys while this call prepared its change (a rotation that
	// another server made first): nothing was changed, and the call may be made again.
	ErrConflict Err = "crypt: the Organization's keys changed meanwhile: try again"
	// ErrRestartFirst means the peer key was rotated before and the caller has not said that every server started since: rotating it
	// now could shut a server out of its cell.
	ErrRestartFirst Err = "crypt: the peer key was rotated before: restart every server first, then say that they were"
	// ErrSnapshot means the Organization's keys are not in memory and the caller's transaction cannot read them: it keeps one
	// snapshot from its start (REPEATABLE READ, SERIALIZABLE), which may be older than a shred, or its context is not the one the
	// door gave it. Call Warm before such a transaction, or run the work at READ COMMITTED.
	ErrSnapshot Err = "crypt: the keys are not in memory and this transaction cannot read them as they are now"
	// ErrStale means a value names a key version this process has not read yet, and it read the keys less than a second ago: the
	// Organization rotated on another server since. Nothing is wrong with the value; the call may be made again a moment later.
	ErrStale Err = "crypt: the value names a key newer than the keys in memory: try again in a moment"
	// ErrKeyRefused means the key service would not unwrap a key the store holds: it keeps other material under the reference (a
	// deploy not finished, a misconfiguration), or the wrapped bytes were changed. It says nothing about the sealed value.
	ErrKeyRefused Err = "crypt: the key service would not unwrap the key"
	// ErrNotConfigured means a service made without something it needs.
	ErrNotConfigured Err = "crypt: the service is missing a provider, a clock or a reference policy"
)
