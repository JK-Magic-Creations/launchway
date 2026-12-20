package crypt

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"regexp"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// MACLen is the length of a MAC: one byte for the version of the key, then 32 bytes of HMAC-SHA-256, none of them cut.
const MACLen = 1 + sha256.Size

var macLabel = regexp.MustCompile(`^[a-z][a-z0-9_/-]{0,62}$`)

// MAC is the keyed MAC of the parts under the Organization's index key, for the use the label names: a bearer credential that is not stored
// but made again, for one. The label is part of what is MACed, with its own domain prefix that no blind index and no other label shares, so a
// MAC of one use is no MAC of another, whatever the parts are: give each use its own label, which names the use and its version
// ("launchway/item-read/v1"). The parts are length-prefixed, so ("ab","c") and ("a","bc") differ. The result holds the key's version, so
// CheckMAC finds the key after a rotation for as long as the key is kept.
func (s *Service) MAC(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, label string, parts ...[]byte) ([]byte, error) {
	org := scopeOrg(scope)
	if org == uuid.Nil || !macLabel.MatchString(label) {
		return nil, ErrInvalid
	}
	key, version, err := s.activeKey(ctx, tx, org, PurposeIndex)
	if err != nil {
		return nil, err
	}
	defer clear(key[:])
	return macOf(&key, version, label, parts), nil
}

// CheckMAC says whether got is the MAC of the parts for the label, under the key of the version it names, compared in constant time. A
// MAC of a key that is gone, or of a version nobody had (or that this server has not heard of yet, which a retry a moment later settles), is
// not an error: it is not the MAC.
func (s *Service) CheckMAC(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, label string, got []byte, parts ...[]byte) (bool, error) {
	org := scopeOrg(scope)
	if org == uuid.Nil || !macLabel.MatchString(label) {
		return false, ErrInvalid
	}
	if len(got) != MACLen || got[0] == 0 {
		return false, nil
	}
	key, err := s.keyOfVersion(ctx, tx, org, PurposeIndex, uint32(got[0]))
	if errors.Is(err, ErrNoKey) || errors.Is(err, ErrDestroyed) || errors.Is(err, ErrStale) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer clear(key[:])
	return hmac.Equal(macOf(&key, uint32(got[0]), label, parts), got), nil
}

func macOf(key *[keyLen]byte, version uint32, label string, parts [][]byte) []byte {
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte("launchway/crypt/v1/mac\x00"))
	for _, f := range append([][]byte{[]byte(label)}, parts...) {
		mac.Write(binary.AppendUvarint(nil, uint64(len(f))))
		mac.Write(f)
	}
	var number [4]byte
	binary.BigEndian.PutUint32(number[:], version)
	return mac.Sum([]byte{number[3]})
}
