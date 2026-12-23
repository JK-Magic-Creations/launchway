package access

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

// A ceremony that starts before anybody is signed in costs no row: the browser's cookie holds it, sealed by the server for one
// purpose (the sealed column), one ceremony id and this installation's origin, until a time. Nobody but the server can make or
// read one, and no count of ceremonies under way exists for anybody to fill. Its end writes the row, already used: the row's
// key lets that happen once, whichever server is asked. A row is kept for an hour after its cookie has ended (the sweep), so a
// server's clock that lags the database's cannot use one twice.
//
// What holds a ceremony to a browser is that the browser holds the cookie, as it was when the row kept the cookie's hash.

// carried is what a sealed ceremony cookie holds.
type carried struct {
	Kind      string    `json:"k"`
	Origin    string    `json:"o"`
	Expires   int64     `json:"x"`
	Started   int64     `json:"s,omitempty"`
	Challenge []byte    `json:"c,omitempty"`
	Handle    []byte    `json:"h,omitempty"`
	Operator  uuid.UUID `json:"op,omitzero"`
	HostCode  uuid.UUID `json:"hc,omitzero"`
	Org       uuid.UUID `json:"org,omitzero"`
	Invite    uuid.UUID `json:"inv,omitzero"`
	Code      uuid.UUID `json:"rc,omitzero"`
	// A trip to a provider.
	Connection uuid.UUID `json:"con,omitzero"`
	Session    uuid.UUID `json:"ses,omitzero"`
	ReturnTo   string    `json:"to,omitempty"`
	Exchange   string    `json:"ex,omitempty"`
}

// carry seals a ceremony into the value of its cookie.
func (s *Service) carry(id uuid.UUID, c carried, seal func(plain []byte) (crypt.Sealed, error)) (string, error) {
	now := s.clock.Now()
	c.Origin, c.Expires = s.rp.Origin, now.Add(CeremonyLife).UnixMilli()
	// No escaping for HTML: a return path of many ampersands would otherwise be six times its length in the cookie.
	var plain bytes.Buffer
	enc := json.NewEncoder(&plain)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(c); err != nil {
		return "", err
	}
	sealed, err := seal(plain.Bytes())
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(append(id[:], sealed.Bytes()...)), nil
}

// isCarried says a cookie's value is not the token of a row, which a ceremony started by a server of an earlier version has and
// which still ends the old way.
func isCarried(cookie string) bool { return cookie != "" && len(cookie) != tokenChars }

// sealedParts reads the id and the envelope of a sealed cookie's value.
func sealedParts(cookie string) (uuid.UUID, crypt.Sealed, bool) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(cookie)
	if err != nil || len(raw) <= 16 {
		return uuid.Nil, crypt.Sealed{}, false
	}
	id, err := uuid.FromBytes(raw[:16])
	if err != nil || id == uuid.Nil {
		return uuid.Nil, crypt.Sealed{}, false
	}
	sealed, err := crypt.ParseSealed(raw[16:])
	return id, sealed, err == nil
}

// uncarry opens what a cookie holds. A value this server did not seal for this purpose and id, another installation's or one
// past its time is refused.
func (s *Service) uncarry(cookie string, open func(id uuid.UUID, sealed crypt.Sealed) ([]byte, error)) (uuid.UUID, carried, error) {
	id, sealed, ok := sealedParts(cookie)
	if !ok {
		return uuid.Nil, carried{}, errRefused
	}
	plain, err := open(id, sealed)
	if errors.Is(err, crypt.ErrCannotOpen) || errors.Is(err, crypt.ErrNoKey) || errors.Is(err, crypt.ErrDestroyed) || errors.Is(err, crypt.ErrStale) {
		return uuid.Nil, carried{}, errors.Join(errRefused, err)
	}
	if err != nil {
		return uuid.Nil, carried{}, err
	}
	var c carried
	if err = json.Unmarshal(plain, &c); err != nil || c.Origin != s.rp.Origin || !s.clock.Now().Before(time.UnixMilli(c.Expires)) {
		return uuid.Nil, carried{}, errRefused
	}
	return id, c, nil
}
