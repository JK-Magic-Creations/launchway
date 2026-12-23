package stations

import (
	"context"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations/internal/itemdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The read credential of an item: a bearer text that reads ONE repository of the item's Organization, over HTTPS, for as long as the item is
// leased to the Station it was made for, under the fence it was made under, and the lease has not ended. It is stored nowhere. Its secret is
// a MAC under the Organization's key over a label of this use, the Organization, the item, the fence, the repository and the Station that
// holds the item, so it is made again when it is checked: a credential for another item, fence, repository or Station is not this one, and
// a new fence (the item went to another Station, or was claimed again) makes every older credential worthless with nothing to revoke. When
// the item is stopped, finishes, fails, is lost or its lease ends, the credential does not work. It is made by the module that owns the item
// (Units.MintReadIn) and read by the Git door (Queue.VerifyRead).

// ReadPrefix begins the text of a read credential.
const ReadPrefix = "lwj_"

// readLabel names the use of the Organization's key that makes read credentials; no other use shares it, and the key service puts it in what
// it MACs with a domain prefix of its own.
const readLabel = "launchway/item-read/v1"

// The shape of the text: the prefix, then as hexadecimal digits the Organization, the item and the repository (32 each), the fence (16) and
// the MAC (66: one byte of the key's version and the 32 bytes of HMAC-SHA-256, none cut).
const (
	readIDChars  = 32
	readFenceLen = 16
	readMACChars = 66
	readTextLen  = len(ReadPrefix) + 3*readIDChars + readFenceLen + readMACChars
)

// ErrReadRefused is a text that is no live read credential: of any shape that is wrong, any item that is not leased to a Station that is not
// revoked under the fence, any MAC that does not match. It says no more than that, so a guess learns nothing.
var ErrReadRefused = errors.New("stations: the read credential is not valid")

// Keys is the part of the key service that makes and checks the MAC of a read credential (crypt.Service has both).
type Keys interface {
	MAC(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, label string, parts ...[]byte) ([]byte, error)
	CheckMAC(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, label string, got []byte, parts ...[]byte) (bool, error)
}

// ReadCredential is a read credential as it is made. Text is the whole credential: it is not stored, so it must not be logged or recorded
// (an entry may name the item, never the text).
type ReadCredential struct {
	Text string
	// ExpiresAt is when the lease the credential was made under ends. A renewed lease lengthens the life of the credential, a lease that
	// is lost ends it sooner, so this is no promise.
	ExpiresAt time.Time
}

// ReadGrant is what a live read credential lets its holder do.
type ReadGrant struct {
	Organization, Item, Station, Repository uuid.UUID
	Fence                                   int64
	// LeaseExpires is when the item's lease ends now.
	LeaseExpires time.Time
}

func hexID(id uuid.UUID) string { return hex.EncodeToString(id[:]) }

func idOfHex(s string) (uuid.UUID, bool) {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 16 {
		return uuid.Nil, false
	}
	return uuid.UUID(b), true
}

// IsReadCredential says whether the text begins as a read credential does.
func IsReadCredential(text string) bool { return strings.HasPrefix(text, ReadPrefix) }

type readText struct {
	org, item, repository uuid.UUID
	fence                 int64
	mac                   []byte
}

func parseRead(text string) (readText, bool) {
	// One text, one spelling: lower-case hexadecimal only, so no two texts name the same credential.
	if len(text) != readTextLen || !strings.HasPrefix(text, ReadPrefix) || text != strings.ToLower(text) {
		return readText{}, false
	}
	rest := text[len(ReadPrefix):]
	org, ok1 := idOfHex(rest[:readIDChars])
	item, ok2 := idOfHex(rest[readIDChars : 2*readIDChars])
	repo, ok3 := idOfHex(rest[2*readIDChars : 3*readIDChars])
	fenceHex := rest[3*readIDChars : 3*readIDChars+readFenceLen]
	mac, err := hex.DecodeString(rest[3*readIDChars+readFenceLen:])
	_, fenceErr := hex.DecodeString(fenceHex) // digits only: ParseInt would also take a sign
	fence, err2 := strconv.ParseInt(fenceHex, 16, 64)
	if !ok1 || !ok2 || !ok3 || err != nil || fenceErr != nil || err2 != nil || fence < 0 {
		return readText{}, false
	}
	return readText{org: org, item: item, repository: repo, fence: fence, mac: mac}, true
}

// ReadOrganization is the Organization a text names, without checking anything else: the door finds the Organization's rows by it. A text
// that is not the shape of a read credential names none.
func ReadOrganization(text string) (uuid.UUID, bool) {
	t, ok := parseRead(text)
	return t.org, ok
}

// macParts are what the MAC of a read credential is made over: the Organization, the item, the fence, the repository and the Station.
func macParts(org, item uuid.UUID, fence int64, repository, station uuid.UUID) [][]byte {
	return [][]byte{org[:], item[:], strconv.AppendInt(nil, fence, 10), repository[:], station[:]}
}

// MintReadIn makes the read credential of an item for one repository, in the unit's transaction: the Station must hold the item under the
// fence (as HeldIn says), and the item must be of a kind the unit's module declared. It writes nothing: the credential is made again each
// time it is checked. A queue that was made without the key service refuses with ErrConfig.
func (x *Units) MintReadIn(ctx context.Context, u *work.Unit, station, item uuid.UUID, fence int64, repository uuid.UUID) (ReadCredential, error) {
	if repository == uuid.Nil || fence < 0 {
		return ReadCredential{}, ErrItem
	}
	if x == nil || x.q == nil || x.q.keys == nil {
		return ReadCredential{}, ErrConfig
	}
	held, err := x.HeldIn(ctx, u, station, item, fence)
	if err != nil {
		return ReadCredential{}, err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return ReadCredential{}, err
	}
	org := k.Scope.Organization().ID()
	mac, err := x.q.keys.MAC(ctx, k.Tx, k.Scope, readLabel, macParts(org, item, fence, repository, station)...)
	if err != nil {
		return ReadCredential{}, err
	}
	text := ReadPrefix + hexID(org) + hexID(item) + hexID(repository) + padFence(fence) + hex.EncodeToString(mac)
	return ReadCredential{Text: text, ExpiresAt: held.LeaseExpires}, nil
}

func padFence(fence int64) string {
	s := strconv.FormatInt(fence, 16)
	return strings.Repeat("0", readFenceLen-len(s)) + s
}

// VerifyRead says what a text may read, if it is a live read credential of the scope's Organization: the item is leased to a Station that is
// not revoked, under the fence the text names, it was not stopped, its lease has not ended (readUntil), and the MAC is the one the key service makes for this item,
// fence, repository and that Station (checked in constant time). Every other case is ErrReadRefused. It writes nothing.
func (q *Queue) VerifyRead(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, text string) (ReadGrant, error) {
	t, ok := parseRead(text)
	if !ok || t.org != scope.Organization().ID() || q.keys == nil {
		return ReadGrant{}, ErrReadRefused
	}
	row, err := itemdb.New(tx).GetItemRead(ctx, itemdb.GetItemReadParams{OrgID: t.org, ID: t.item})
	if tenancy.IsNoRows(err) {
		return ReadGrant{}, ErrReadRefused
	}
	if err != nil {
		return ReadGrant{}, err
	}
	if row.State != "leased" || row.Stopped || row.StationID == nil || row.LeaseExpiresAt == nil || row.StationRevoked || row.Fence != t.fence || !q.readUntil(*row.LeaseExpiresAt, row.RenewedAt).After(q.clock.Now()) {
		return ReadGrant{}, ErrReadRefused
	}
	same, err := q.keys.CheckMAC(ctx, tx, scope, readLabel, t.mac, macParts(t.org, t.item, t.fence, t.repository, *row.StationID)...)
	if err != nil {
		return ReadGrant{}, err
	}
	if !same {
		return ReadGrant{}, ErrReadRefused
	}
	return ReadGrant{Organization: t.org, Item: t.item, Station: *row.StationID, Repository: t.repository, Fence: row.Fence, LeaseExpires: q.readUntil(*row.LeaseExpiresAt, row.RenewedAt)}, nil
}

// readUntil is when a read credential ends: with the lease, and never later than one lease of the common length after the last renewal. A
// Station that is not heard of may keep its work for longer, and reads nothing meanwhile.
func (q *Queue) readUntil(expires time.Time, renewed *time.Time) time.Time {
	if renewed == nil {
		return expires
	}
	if short := renewed.Add(q.limits.Lease); short.Before(expires) {
		return short
	}
	return expires
}
