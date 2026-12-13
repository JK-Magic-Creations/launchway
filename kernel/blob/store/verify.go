package store

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"
)

// Verifying wraps body so that what is read is checked against the declared size and SHA-256: more bytes than declared stop
// the read with ErrSizeMismatch, and at the end of the body fewer bytes (ErrSizeMismatch) or another digest
// (ErrDigestMismatch) are an error instead of io.EOF. The caller must treat any error as "do not keep what was written".
func Verifying(body io.Reader, size int64, sha256hex string) *VerifyingReader {
	return &VerifyingReader{src: io.LimitReader(body, size+1), want: size, digest: sha256hex, sum: sha256.New()}
}

// VerifyingReader is the reader Verifying makes.
type VerifyingReader struct {
	src    io.Reader
	sum    hash.Hash
	digest string
	want   int64
	n      int64
}

// Read reads from the body, hashing what it returns.
func (v *VerifyingReader) Read(p []byte) (int, error) {
	n, err := v.src.Read(p)
	v.n += int64(n)
	_, _ = v.sum.Write(p[:n]) // hash.Hash.Write never fails
	if v.n > v.want {
		return n, ErrSizeMismatch
	}
	if err == nil && v.n == v.want {
		// The declared number of bytes has been read: look for one more now, so a body that is longer than declared is found
		// even by a reader (an HTTP transport) that stops at the declared length.
		var one [1]byte
		m, perr := v.src.Read(one[:])
		if m > 0 {
			return n, ErrSizeMismatch
		}
		err = perr
	}
	if err == io.EOF {
		if v.n != v.want {
			return n, ErrSizeMismatch
		}
		if hex.EncodeToString(v.sum.Sum(nil)) != v.digest {
			return n, ErrDigestMismatch
		}
	}
	return n, err
}

// SHA256Hex is the SHA-256 of b in lower-case hex.
func SHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
