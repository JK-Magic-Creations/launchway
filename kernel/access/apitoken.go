package access

// API tokens are the credential of a program: a member's personal token ("lwp_") and a service account's or agent's ("lws_"). The
// text is the prefix, then the Organization's id, the token's id and a 32-byte secret as one fixed-width base 62 number, then a
// checksum of what came before: a text that is not a token is refused without a database read, and a text that is one names the
// Organization and the row it is found by, so nothing is looked up across Organizations. The row keeps only the SHA-256 of the
// secret, sealed under the Organization's key with the row as its binding, as an invitation and a join code are kept (the design's
// keyed index of the secret cannot be stored here: a blind index must index a sealed column of its own table, and a token has none):
// a copy of the table is no token, and destroying the Organization's key makes every verifier useless. A token has no life beyond
// its expiry, and ends earlier when revoked or when its holder ends; every server learns of the end from the feed within two seconds.

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The prefixes of the texts of API tokens.
const (
	PrefixPersonal = "lwp_"
	PrefixService  = "lws_"
)

// The lives of API tokens. A token has no life of its own choosing beyond these bounds: a life of zero is no token. A personal token
// lives PersonalLife unless its maker chooses another, and never more than PersonalMaxLife; a service account's token lives at most
// ServiceLife and an agent's at most AgentLife.
const (
	PersonalLife    = 90 * 24 * time.Hour
	PersonalMaxLife = 365 * 24 * time.Hour
	ServiceLife     = 90 * 24 * time.Hour
	AgentLife       = 30 * 24 * time.Hour
	// MinTokenLife is the shortest life of any token.
	MinTokenLife = 24 * time.Hour
	// MaxTokenName is the most characters in the name a maker gives a token.
	MaxTokenName = 60
)

// The holders of tokens: a member (a person's token) and a service account (a program's, a service's or an agent's).
const (
	HolderMember  = "member"
	HolderService = "service"
)

// The ways a token's maker is told: a member made it, or the host did.
const (
	MadeByMember = "member"
	MadeByHost   = "host"
)

// The reasons a token ends before its expiry.
const (
	RevokedByMaker     = "revoked"
	RevokedHolderGone  = "holder_disabled"
	RevokedByReplacing = "replaced"
	// RevokedRoleChanged: the holder's role changed to one that holds less than the one it had.
	RevokedRoleChanged = "role_changed"
	// RevokedConnection is what the ledger says of a token made on the word of an identity provider when the maker's link to it ended; the
	// row of one that ended with a link or a connection says RevokedByMaker.
	RevokedConnection = "connection_ended"
)

// MaxLiveTokens is the most live tokens (neither expired nor revoked) one holder may have at once.
const MaxLiveTokens = 100

// The kinds of the entries about API tokens, in an Organization's ledger.
const (
	KindTokenIssued  entry.Kind = "access.token.issued"
	KindTokenRevoked entry.Kind = "access.token.revoked"
	KindTokenUsed    entry.Kind = "access.token.used"
)

// tokenSpecs are the kinds of the entries about API tokens. No entry holds a token's text, secret or verifier.
func tokenSpecs() []entry.Spec {
	id := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldUUID} }
	text := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldString, Max: 40} }
	return []entry.Spec{
		{Kind: KindTokenIssued, Explain: "An API token was made for a member or a service account, with the role it may use and the time it ends; the text of the token is never recorded.", Fields: []entry.Field{
			id("token"), text("holder_kind"), id("holder"), text("role"), text("prefix"), {Name: "expires_at", Type: entry.FieldTime}, text("created_by_kind"), id("connection"),
		}},
		{Kind: KindTokenRevoked, Explain: "An API token ended before its expiry: revoked by its maker, or ended with its holder or with the provider connection it was made through.", Fields: []entry.Field{
			id("token"), text("holder_kind"), id("holder"), text("reason"),
		}},
		{Kind: KindTokenUsed, Explain: "What a server counted of the use of an API token in one hour: how many requests were made with it and from how many networks; counts only, never an address.", Fields: []entry.Field{
			id("token"), {Name: "hour", Type: entry.FieldTime}, {Name: "requests", Type: entry.FieldInt}, {Name: "networks", Type: entry.FieldInt},
		}},
	}
}

// Errors of API tokens.
var (
	// ErrLife: a token's life is not within the bounds of its holder's kind.
	ErrLife = errors.New("access: the life of the token is outside its bounds")
	// ErrTokenRole: the role of a token is not a built-in role.
	ErrTokenRole = errors.New("access: no such role for a token")
	// ErrHolder: the holder of a token is not an active member or service account of the Organization.
	ErrHolder = errors.New("access: the holder of the token does not exist or is not active")
	// ErrTokenRequest: the name of a token, its maker or the reason it ended is not valid.
	ErrTokenRequest = errors.New("access: the request for a token is not valid")
	// ErrTokenLimit: the holder has the most live tokens it may have.
	ErrTokenLimit = errors.New("access: the holder has the most live tokens")
	// errTokenRefused: a text that is no token, or one whose secret, expiry or state is not good; answered the same whichever.
	errTokenRefused = errors.New("access: refused")
)

// The shape of a token's text: the prefix, 88 characters that are the number of the 65 bytes of its body (the version, the
// Organization's id, the token's id and the secret) in base 62, and 6 that are the CRC-32 of the first two parts in base 62.
const (
	apiTokenVersion = 1
	apiBodyBytes    = 1 + 16 + 16 + secretBytes
	apiBodyChars    = 88
	apiCheckChars   = 6
	apiPrefixChars  = len(PrefixPersonal)
	apiTokenChars   = apiPrefixChars + apiBodyChars + apiCheckChars
	purposeAPIToken = "api token"
)

// base62Digit is the value of a character of the alphabet 0-9, A-Z, a-z.
func base62Digit(c byte) (int, bool) {
	switch {
	case '0' <= c && c <= '9':
		return int(c - '0'), true
	case 'A' <= c && c <= 'Z':
		return int(c-'A') + 10, true
	case 'a' <= c && c <= 'z':
		return int(c-'a') + 36, true
	}
	return 0, false
}

// base62Char is the character of a value below 62.
func base62Char(v byte) byte {
	switch {
	case v < 10:
		return '0' + v
	case v < 36:
		return 'A' + v - 10
	}
	return 'a' + v - 36
}

// base62Encode writes the big-endian number raw as exactly width characters, padded on the left with zeros. It reports false when the
// number does not fit; the sizes this file uses always do.
func base62Encode(raw []byte, width int) ([]byte, bool) {
	n := slices.Clone(raw)
	out := make([]byte, width)
	for i := width - 1; i >= 0; i-- {
		rem := 0
		for j := range n {
			cur := rem<<8 | int(n[j])
			n[j], rem = byte(cur/62&0xff), cur%62
		}
		out[i] = base62Char(byte(rem & 0xff))
	}
	for _, b := range n {
		if b != 0 {
			return nil, false
		}
	}
	return out, true
}

// base62Decode reads exactly the characters of text as a big-endian number of size bytes; false for a character outside the
// alphabet or a number that does not fit.
func base62Decode(text string, size int) ([]byte, bool) {
	n := make([]byte, size)
	for i := range len(text) {
		d, ok := base62Digit(text[i])
		if !ok {
			return nil, false
		}
		carry := d
		for j := size - 1; j >= 0; j-- {
			cur := int(n[j])*62 + carry
			n[j], carry = byte(cur&0xff), cur>>8
		}
		if carry != 0 {
			return nil, false
		}
	}
	return n, true
}

// apiCheck is the checksum characters of the prefix and the body characters.
func apiCheck(prefix, body string) ([]byte, bool) {
	sum := crc32.ChecksumIEEE([]byte(prefix + body))
	return base62Encode(binary.BigEndian.AppendUint32(nil, sum), apiCheckChars)
}

// apiTokenText is the text of a token: for the prefix, the Organization, the token and its secret.
func apiTokenText(prefix string, org, id uuid.UUID, secret []byte) (string, bool) {
	raw := append(append(append([]byte{apiTokenVersion}, org[:]...), id[:]...), secret...)
	body, ok := base62Encode(raw, apiBodyChars)
	if !ok {
		return "", false
	}
	check, ok := apiCheck(prefix, string(body))
	if !ok {
		return "", false
	}
	return prefix + string(body) + string(check), true
}

// parsedToken is what the text of a token says.
type parsedToken struct {
	prefix string
	org    uuid.UUID
	id     uuid.UUID
	secret []byte
}

// parseAPIToken reads the text of a token, without any input or output: false for a text of another length, a prefix that is not a
// token's, a character outside the alphabet, a wrong checksum, a version other than 1, an Organization id that is not a UUID of
// version 7 or a token id that is nil.
func parseAPIToken(text string) (parsedToken, bool) {
	return parseSecretBase62(text, PrefixPersonal, PrefixService)
}

// parseSecretBase62 reads a text of the shape of a token's (see parseAPIToken) whose prefix is one of the prefixes given.
func parseSecretBase62(text string, prefixes ...string) (parsedToken, bool) {
	if len(text) != apiTokenChars {
		return parsedToken{}, false
	}
	prefix, rest := text[:apiPrefixChars], text[apiPrefixChars:]
	if !slices.Contains(prefixes, prefix) {
		return parsedToken{}, false
	}
	body, check := rest[:apiBodyChars], rest[apiBodyChars:]
	want, ok := apiCheck(prefix, body)
	if !ok || string(want) != check {
		return parsedToken{}, false
	}
	raw, ok := base62Decode(body, apiBodyBytes)
	if !ok || raw[0] != apiTokenVersion {
		return parsedToken{}, false
	}
	org, err1 := uuid.FromBytes(raw[1:17])
	id, err2 := uuid.FromBytes(raw[17:33])
	if err1 != nil || err2 != nil || org.Version() != 7 || org.Variant() != uuid.RFC4122 || id == uuid.Nil {
		return parsedToken{}, false
	}
	return parsedToken{prefix: prefix, org: org, id: id, secret: raw[33:]}, true
}

// TokenHolder says whose a token is: a member of the Organization, or one of its service accounts.
type TokenHolder struct {
	// Kind is HolderMember or HolderService.
	Kind string
	ID   uuid.UUID
}

// NewToken is what makes a token. Life is how long it lives: within the bounds of its holder's kind, with no default here (the
// operation that makes the token chooses it). CreatedBy is the member who made it, and nil for a token the host made. Provider is the
// connection whose word that member's last proof was, and the zero id for a passkey: the token then ends with their link and with the
// connection.
type NewToken struct {
	Holder        TokenHolder
	Name, Role    string
	Life          time.Duration
	CreatedByKind string
	CreatedBy     uuid.UUID
	Provider      uuid.UUID
}

// Minted is a token that was made. Text is the token itself, shown once: it is never logged and never kept.
type Minted struct {
	ID        uuid.UUID
	Text      string
	ExpiresAt time.Time
}

// scheme is the value the prefix is kept as in a row.
func scheme(prefix string) string { return prefix[:apiPrefixChars-1] }

// validNewToken is whether the name and the maker of a new token are well formed: a name of 1 to MaxTokenName characters, and a
// member as maker exactly when an id is given.
func validNewToken(n NewToken) bool {
	l := utf8.RuneCountInString(n.Name)
	if l < 1 || l > MaxTokenName || !utf8.ValidString(n.Name) {
		return false
	}
	if n.CreatedByKind != MadeByMember && n.CreatedByKind != MadeByHost {
		return false
	}
	if n.Provider != uuid.Nil && n.CreatedByKind != MadeByMember {
		return false
	}
	return (n.CreatedByKind == MadeByMember) == (n.CreatedBy != uuid.Nil)
}

// MintToken makes an API token for a holder of the Organization in the transaction given, and records it in the Organization's
// ledger. The role must be a built-in role; that it is no more than the holder may hold is for the caller to check, since the
// holder's rights are kept elsewhere. A holder that is not an active member or service account is ErrHolder.
func (s *Service) MintToken(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, n NewToken) (Minted, error) {
	if s.rec == nil {
		return Minted{}, ErrConfig
	}
	if !slices.Contains(contract.BuiltInRoles(), n.Role) || n.Holder.Kind == HolderService && !slices.Contains(ServiceRoles(), n.Role) {
		return Minted{}, ErrTokenRole
	}
	if !validNewToken(n) {
		return Minted{}, ErrTokenRequest
	}
	org := scope.Organization().ID()
	_, prefix, err := s.mintBounds(ctx, tx, org, n)
	if err != nil {
		return Minted{}, err
	}
	if err = holdLink(ctx, tx, org, n.Provider, n.CreatedBy); err != nil {
		return Minted{}, err
	}
	id, secret, _, err := newToken()
	if err != nil {
		return Minted{}, err
	}
	defer clear(secret)
	text, ok := apiTokenText(prefix, org, id, secret)
	if !ok {
		return Minted{}, ErrConfig
	}
	sealed, err := s.sealToken(ctx, tx, scope, id, verifier(purposeAPIToken, secret))
	if err != nil {
		return Minted{}, err
	}
	now := s.clock.Now()
	expires := now.Add(n.Life)
	err = tokendb.New(tx).InsertAuth(ctx, tokendb.InsertAuthParams{
		OrgID: org, ID: id, HolderKind: n.Holder.Kind, HolderID: n.Holder.ID, Scheme: scheme(prefix), Name: n.Name, Role: n.Role,
		VerifierSealed: sealed, Now: now, ExpiresAt: expires, CreatedByKind: n.CreatedByKind, CreatedBy: idOrNone(n.CreatedBy), ConnectionID: idOrNone(n.Provider),
	})
	if err != nil {
		return Minted{}, err
	}
	err = s.rec.Record(ctx, tx, scope, issuedEntry(id, n, prefix, expires))
	if err != nil {
		return Minted{}, err
	}
	s.tokenFallback.good(id) // a new token is read before a stranger's guess
	return Minted{ID: id, Text: text, ExpiresAt: expires}, nil
}

// idOrNone is the id as a column that may be unset holds it.
func idOrNone(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// mintBounds takes the holder's lock and holds the token to what the holder is under it: its role (the grant is no more than the
// role the holder has now, not the one the caller saw), the live tokens it has, and the life its tokens may have. It says the longest
// life and the prefix of the text.
func (s *Service) mintBounds(ctx context.Context, tx tenancy.Tx, org uuid.UUID, n NewToken) (time.Duration, string, error) {
	longest, prefix, held, err := holderBounds(ctx, tx, org, n.Holder)
	if err != nil {
		return 0, "", err
	}
	if !s.grantAnyRole && !s.roleWithin(n.Role, held) {
		return 0, "", ErrTokenRole
	}
	live, err := tokendb.New(tx).CountLiveHolderAuths(ctx, tokendb.CountLiveHolderAuthsParams{OrgID: org, HolderKind: n.Holder.Kind, HolderID: n.Holder.ID, Now: s.clock.Now(), RowLimit: MaxLiveTokens})
	if err != nil {
		return 0, "", err
	}
	if live >= MaxLiveTokens {
		return 0, "", ErrTokenLimit
	}
	if n.Life < MinTokenLife || n.Life > longest {
		return 0, "", ErrLife
	}
	return longest, prefix, nil
}

// issuedEntry is the ledger entry of a token that was made: ids and the grant, never the text.
func issuedEntry(id uuid.UUID, n NewToken, prefix string, expires time.Time) entry.Entry {
	facts := map[string]any{
		"token": id, "holder_kind": n.Holder.Kind, "holder": n.Holder.ID, "role": n.Role, "prefix": scheme(prefix),
		"expires_at": expires, "created_by_kind": n.CreatedByKind,
	}
	if n.Provider != uuid.Nil {
		facts["connection"] = n.Provider
	}
	return entry.Entry{Kind: KindTokenIssued, Target: entry.Ref{Kind: "api_token", ID: id}, Facts: facts}
}

// ServiceRoles are the roles a service account or an agent, and so a token of one, can hold: every built-in role but Owner and the one
// that manages people. A program never holds the right to give rights to people.
func ServiceRoles() []string {
	return []string{"viewer", "reporter", "developer", "maintainer", "billing", "auditor"}
}

// holderBounds checks the holder is active in the Organization and says the longest life its tokens may have, the prefix of
// their texts and the holder's role as it is under the lock. It locks the holder's row against a change until the end of the transaction (FOR SHARE), so a removal, a change of
// role or a disabling that runs beside a mint waits for the token to be written and then ends it: no token outlives its holder.
func holderBounds(ctx context.Context, tx tenancy.Tx, org uuid.UUID, h TokenHolder) (time.Duration, string, string, error) {
	switch h.Kind {
	case HolderMember:
		row, err := memberdb.New(tx).LockMember(ctx, memberdb.LockMemberParams{OrgID: org, ID: h.ID})
		if tenancy.IsNoRows(err) || err == nil && row.State != "active" {
			return 0, "", "", ErrHolder
		}
		return PersonalMaxLife, PrefixPersonal, row.Role, err
	case HolderService:
		row, err := tokendb.New(tx).LockServiceAccount(ctx, tokendb.LockServiceAccountParams{OrgID: org, ID: h.ID})
		if tenancy.IsNoRows(err) || err == nil && row.State != "active" {
			return 0, "", "", ErrHolder
		}
		if err != nil {
			return 0, "", "", err
		}
		if row.Kind == "agent" {
			return AgentLife, PrefixService, row.Role, nil
		}
		return ServiceLife, PrefixService, row.Role, nil
	}
	return 0, "", "", ErrHolder
}

// RevokeToken revokes a token of the Organization in the transaction given: from the commit on, every server refuses it within two
// seconds. It is recorded in the Organization's ledger and written to the feed in the same transaction. A token already revoked is left
// as it is and nothing is recorded; a token the Organization does not have is ErrNotFound.
func (s *Service) RevokeToken(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, reason string) error {
	if s.rec == nil {
		return ErrConfig
	}
	if !validRevokeReason(reason) {
		return ErrTokenRequest
	}
	org := scope.Organization().ID()
	q := tokendb.New(tx)
	row, err := q.RevokeAuth(ctx, tokendb.RevokeAuthParams{OrgID: org, ID: id, Now: s.clock.Now(), Reason: reason})
	if tenancy.IsNoRows(err) {
		if _, gerr := q.GetAuth(ctx, tokendb.GetAuthParams{OrgID: org, ID: id}); tenancy.IsNoRows(gerr) {
			return ErrNotFound
		} else if gerr != nil {
			return gerr
		}
		return nil
	}
	if err != nil {
		return err
	}
	if err = writeTokenFeed(ctx, tx, accessdb.InsertAuthFeedRowParams{Kind: feedTokenEnded, OrganizationID: org, TokenID: &id}); err != nil {
		return err
	}
	s.cache.markTokenEnded(id)
	return s.rec.Record(ctx, tx, scope, revokedEntry(id, TokenHolder{Kind: row.HolderKind, ID: row.HolderID}, reason))
}

// revokedEntry is the ledger entry of a token that ended before its expiry.
func revokedEntry(id uuid.UUID, h TokenHolder, reason string) entry.Entry {
	return entry.Entry{Kind: KindTokenRevoked, Target: entry.Ref{Kind: "api_token", ID: id}, Facts: map[string]any{
		"token": id, "holder_kind": h.Kind, "holder": h.ID, "reason": reason,
	}}
}

// EndHolderTokens revokes every live token of a member or a service account of the Organization, in the transaction given, and says
// how many it revoked. Each is recorded in the Organization's ledger, and one row of the feed tells every server to forget the
// holder's tokens and what it knew of the holder's rights, even when none was live.
func (s *Service) EndHolderTokens(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, h TokenHolder, reason string) (int64, error) {
	if s.rec == nil {
		return 0, ErrConfig
	}
	if !validRevokeReason(reason) || h.Kind != HolderMember && h.Kind != HolderService || h.ID == uuid.Nil {
		return 0, ErrTokenRequest
	}
	org := scope.Organization().ID()
	ended, err := tokendb.New(tx).EndHolderAuths(ctx, tokendb.EndHolderAuthsParams{OrgID: org, HolderKind: h.Kind, HolderID: h.ID, Now: s.clock.Now(), Reason: reason})
	if err != nil {
		return 0, err
	}
	if err = writeTokenFeed(ctx, tx, accessdb.InsertAuthFeedRowParams{Kind: feedHolderChanged, OrganizationID: org, HolderID: &h.ID}); err != nil {
		return 0, err
	}
	s.cache.dropHolder(org, h.ID)
	for _, t := range ended {
		s.cache.markTokenEnded(t.ID)
	}
	for _, t := range ended {
		if err = s.rec.Record(ctx, tx, scope, revokedEntry(t.ID, h, reason)); err != nil {
			return 0, err
		}
	}
	return int64(len(ended)), nil
}

func validRevokeReason(reason string) bool {
	return reason == RevokedByMaker || reason == RevokedHolderGone || reason == RevokedByReplacing || reason == RevokedRoleChanged
}

// writeTokenFeed writes a row of the tokens' feed in the caller's transaction.
func writeTokenFeed(ctx context.Context, tx tenancy.Tx, p accessdb.InsertAuthFeedRowParams) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	p.ID = id
	return accessdb.New(tx).InsertAuthFeedRow(ctx, p)
}
