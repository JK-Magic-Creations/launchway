package crypt

import "context"

// KeyRef names a key-encryption key at a key service: an opaque, stable name the provider understands (a path in a keyring, the
// identifier of a key at a cloud key service, a customer's key). It is not secret, and it is stored beside each wrapped key.
type KeyRef string

// KeyProvider wraps and unwraps data keys under key-encryption keys it holds or reaches. The platform never holds a key-
// encryption key it does not have to: with a cloud or customer key service the key-encryption key never leaves the service,
// and only 32-byte data keys travel to it and back.
//
// What an implementation must guarantee (docs/crypt.md has the reasons):
//
//   - Wrap and Unwrap are authenticated: Unwrap returns the key only for the bytes Wrap returned, under the same ref and the
//     same context, and fails for any other bytes or any other context. The context is the Organization, purpose and version
//     of the key; a provider that cannot bind it (some key services take it as an encryption context or additional data)
//     is not usable.
//   - Neither method keeps, logs or returns in an error the key, the wrapped bytes or the context's contents.
//   - Unwrap works for everything that Wrap ever returned for that ref, for as long as the ref is not revoked, across the
//     provider's own rotation of the key material behind the ref.
//   - Errors say why, by wrapping one of ErrUnknownRef (no such ref), ErrKeyRevoked (the key is gone for good: a customer's
//     revocation is a crypto-shred of what it protected) or ErrKeyUnavailable (not now, try again). Any other error is
//     treated as ErrKeyUnavailable.
//   - Both honour the context's end, and are safe for concurrent use.
type KeyProvider interface {
	// Wrap returns the dataKey sealed under the key-encryption key ref, bound to the context bytes.
	Wrap(ctx context.Context, ref KeyRef, dataKey, bound []byte) ([]byte, error)
	// Unwrap returns the data key that Wrap sealed. The caller clears the returned slice when it is done with it.
	Unwrap(ctx context.Context, ref KeyRef, wrapped, bound []byte) ([]byte, error)
}
