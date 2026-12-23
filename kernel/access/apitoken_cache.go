package access

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The tokens' rows of the feed (kernel.token_feed): a token ended, and a holder whose tokens all ended.
const (
	feedTokenEnded    = "token_ended"
	feedHolderChanged = "holder_changed"
)

// maxCachedTokens is the most tokens a server keeps in memory. A server that is full forgets one it holds to keep another: the
// forgotten one is read again from the database when it is next used.
const maxCachedTokens = 65536

// tokenEntry is a token as a server keeps it: what the database says of it, never its secret, and the verifier opened.
type tokenEntry struct {
	org    uuid.UUID
	id     uuid.UUID
	holder TokenHolder
	role   string
	prefix string
	// account is the kind of the service account that holds the token ("service" or "agent"), and "" for a member's token.
	account   string
	verifier  []byte
	expiresAt time.Time
	revoked   bool
	// readAt is the server's time when the token was read from the database.
	readAt time.Time
}

// tokenMarkFor is how long the memory remembers that the feed said a token ended. A read of the database that began before the row
// was applied can only land while its request lives: a request is bounded by the server's 30 second read and write timeouts, and the
// feed's own bound (trustedFor) is added; a minute is longer than both, and a token read after that sees the row.
const tokenMarkFor = time.Minute

// localMarkFor is how long a server refuses a token it is revoking in a transaction that has not ended. Past it the mark is
// forgotten: a transaction that rolled back leaves the token to be read again, and one that committed has been in the feed for longer
// than the feed's bound.
const localMarkFor = 10 * time.Second

// token returns a token of the Organization the memory holds, while the memory is trusted and the token was read less than maxAge
// ago. A token held under another Organization is not the one asked for: it is not returned.
func (c *cache) token(org, id uuid.UUID) (tokenEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.tokens[id]
	now := c.clock.Now()
	if !ok || e.org != org || !c.trustedLocked(now) || now.Before(e.readAt) || now.Sub(e.readAt) >= maxAge {
		return tokenEntry{}, false
	}
	return *e, true
}

// tokenEnded says whether the feed said the token ended, or this server is revoking it: it is refused without a read.
func (c *cache) tokenEnded(id uuid.UUID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tokenEndedLocked(id)
}

func (c *cache) tokenEndedLocked(id uuid.UUID) bool {
	if _, gone := c.endedTokens[id]; gone {
		return true
	}
	until, local := c.localEnded[id]
	return local && c.clock.Now().Before(until)
}

// putToken keeps a token read from the database whose secret matched, unless the memory was emptied or a holder's tokens ended
// since the read began, or the feed said the token or its Organization ended or changed.
func (c *cache) putToken(e tokenEntry, epoch uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch != c.epoch || c.tokenEndedLocked(e.id) {
		return
	}
	if _, gone := c.endedOrgs[e.org]; gone {
		return
	}
	if _, held := c.tokens[e.id]; !held && len(c.tokens) >= maxCachedTokens {
		for id := range c.tokens {
			delete(c.tokens, id)
			break
		}
	}
	c.tokens[e.id] = &e
}

// markTokenEnded forgets a token this server is revoking and refuses it here at once, for localMarkFor.
func (c *cache) markTokenEnded(id uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.tokens, id)
	c.localEnded[id] = c.clock.Now().Add(localMarkFor)
}

// dropHolder forgets the tokens of a holder, and what the memory knew of the holder's rights, and every read under way.
func (c *cache) dropHolder(org, holder uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropHolderLocked(org, holder)
}

func (c *cache) dropHolderLocked(org, holder uuid.UUID) {
	for id, e := range c.tokens {
		if e.org == org && e.holder.ID == holder {
			delete(c.tokens, id)
		}
	}
	c.rights.dropMember(memberKey{org: org, member: holder})
	c.rights.dropMember(memberKey{org: org, member: holder, service: true})
	c.epoch++
}

// applyTokenRowLocked takes in a row of the tokens' feed: a token that ended is forgotten and never kept again, and a holder's
// tokens are all forgotten.
func (c *cache) applyTokenRowLocked(r feedRow, at mark) {
	switch {
	case r.kind == feedTokenEnded && r.token != nil:
		delete(c.tokens, *r.token)
		c.endedTokens[*r.token] = at
	case r.kind == feedHolderChanged && r.holder != nil && r.org != nil:
		c.dropHolderLocked(*r.org, *r.holder)
	}
}

// verifyToken judges the text of a token: errTokenRefused for a text that is no token, a secret that is not the token's, a token that
// expired or was revoked, one that does not exist, one of an Organization that does not exist or is being deleted, and a key that was
// destroyed, all the same; any other error is the server's (ErrBusy when the memory cannot answer and no place is free to read, or
// the key service cannot be reached). A text that is no token costs no read; a secret the memory knows costs none; any other costs
// the hash of the secret, one read of the Organization's row of the token and one use of its key. Only a token whose secret matched
// is kept in memory, so a guess at an id is never answered faster than the first, and no guess fills the memory.
func (s *Service) verifyToken(ctx context.Context, text string) (tokenEntry, error) {
	p, ok := parseAPIToken(text)
	if !ok {
		return tokenEntry{}, errTokenRefused
	}
	defer clear(p.secret)
	got := verifier(purposeAPIToken, p.secret)
	if s.cache.tokenEnded(p.id) {
		sameVerifier(got, s.dummyVerifier)
		return tokenEntry{}, errTokenRefused
	}
	if e, held := s.cache.token(p.org, p.id); held && sameVerifier(got, e.verifier) {
		return judgeToken(e, p, s.clock.Now())
	}
	e, epoch, err := s.token(ctx, p)
	switch {
	case errors.Is(err, errTokenRefused):
		sameVerifier(got, s.dummyVerifier)
		return tokenEntry{}, errTokenRefused
	case err != nil:
		return tokenEntry{}, err
	}
	if !sameVerifier(got, e.verifier) {
		return tokenEntry{}, errTokenRefused
	}
	s.cache.putToken(e, epoch)
	return judgeToken(e, p, s.clock.Now())
}

// judgeToken is the answer for a token whose secret matched: its prefix is the text's and it is neither revoked nor expired.
func judgeToken(e tokenEntry, p parsedToken, now time.Time) (tokenEntry, error) {
	if e.prefix != p.prefix || e.revoked || !now.Before(e.expiresAt) {
		return tokenEntry{}, errTokenRefused
	}
	return e, nil
}

// token reads a token from the database through the places for tokens, and returns it with the epoch the read began in; the
// caller keeps it once its secret matched. A token that is not there, or whose Organization is not, is errTokenRefused after the work
// of one that is: an existing Organization seals a verifier no token has with its key, as opening a token's verifier does.
func (s *Service) token(ctx context.Context, p parsedToken) (tokenEntry, uint64, error) {
	release, ok := s.tokenFallback.take(ctx, p.id)
	if !ok {
		return tokenEntry{}, 0, ErrBusy
	}
	defer release()
	epoch := s.cache.begin()
	readAt := s.clock.Now()
	var e tokenEntry
	err := s.door.Org(ctx, p.org, true, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		row, err := tokendb.New(tx).GetAuth(ctx, tokendb.GetAuthParams{OrgID: p.org, ID: p.id})
		if tenancy.IsNoRows(err) {
			if _, serr := s.sealToken(ctx, tx, scope, p.id, s.dummyVerifier); serr != nil {
				return serr
			}
			return errTokenRefused
		}
		if err != nil {
			return err
		}
		plain, err := s.openToken(ctx, tx, scope, row.ID, row.VerifierSealed)
		if err != nil {
			return err
		}
		e = tokenEntry{
			org: p.org, id: row.ID, holder: TokenHolder{Kind: row.HolderKind, ID: row.HolderID}, role: row.Role, prefix: row.Scheme + "_", account: row.AccountKind,
			verifier: plain, expiresAt: row.ExpiresAt, revoked: row.RevokedAt != nil, readAt: readAt,
		}
		return nil
	})
	if err = tokenReadError(err); err != nil {
		return tokenEntry{}, 0, err
	}
	s.tokenFallback.good(p.id)
	return e, epoch, nil
}

// grantOf is the role a live token of the Organization was made with, for the check of what a request may do: errTokenRefused when
// the token is not there, ended or expired. It does not check a secret (the request was authenticated with it a moment before), so
// it never keeps what it reads.
func (s *Service) grantOf(ctx context.Context, org, id uuid.UUID) (string, error) {
	if s.cache.tokenEnded(id) {
		return "", errTokenRefused
	}
	now := s.clock.Now()
	if e, held := s.cache.token(org, id); held {
		if e.revoked || !now.Before(e.expiresAt) {
			return "", errTokenRefused
		}
		return e.role, nil
	}
	release, ok := s.tokenFallback.takeKnown(ctx)
	if !ok {
		return "", ErrBusy
	}
	defer release()
	var role string
	err := s.door.Org(ctx, org, true, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error {
		row, err := tokendb.New(tx).GetAuth(ctx, tokendb.GetAuthParams{OrgID: org, ID: id})
		if tenancy.IsNoRows(err) || err == nil && (row.RevokedAt != nil || !now.Before(row.ExpiresAt)) {
			return errTokenRefused
		}
		role = row.Role
		return err
	})
	if err = tokenReadError(err); err != nil {
		return "", err
	}
	return role, nil
}

// tokenReadError is the answer a failed read of a token gives: the one refusal for an Organization that is not there and a key that is
// gone, the busy error for a key that cannot be used now, any other error as it is, and nil for none.
func tokenReadError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrGone) || errors.Is(err, tenancy.ErrNoScope):
		// No key was used for an Organization that does not exist: the residual of this answer is told in the design of tokens.
		return errTokenRefused
	case errors.Is(err, crypt.ErrDestroyed) || errors.Is(err, crypt.ErrNoKey) || errors.Is(err, crypt.ErrKeyRevoked) || errors.Is(err, crypt.ErrCannotOpen):
		// The Organization's key is gone, or its row does not open: the token cannot be told from one that does not exist.
		return errTokenRefused
	case errors.Is(err, crypt.ErrKeyUnavailable) || errors.Is(err, crypt.ErrKeyRefused) || errors.Is(err, crypt.ErrConflict) ||
		errors.Is(err, crypt.ErrStale) || errors.Is(err, crypt.ErrSnapshot):
		// The key cannot be used now: the server could not check the token, which is no word on the token.
		return ErrBusy
	}
	return err
}

// sealToken and openToken seal and open a token's verifier under the Organization's key for the row of the token.
func (s *Service) sealToken(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, row uuid.UUID, plain []byte) (crypt.Sealed, error) {
	if s.tokenCrypt != nil {
		if err := s.tokenCrypt("seal"); err != nil {
			return crypt.Sealed{}, err
		}
	}
	return s.keys.Seal(ctx, tx, scope, s.cols.apiToken, row, plain)
}

func (s *Service) openToken(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, row uuid.UUID, sealed crypt.Sealed) ([]byte, error) {
	if s.tokenCrypt != nil {
		if err := s.tokenCrypt("open"); err != nil {
			return nil, err
		}
	}
	return s.keys.Open(ctx, tx, scope, s.cols.apiToken, row, sealed)
}

// readTokenFeed reads the tokens' feed from the key on, at most feedPages pages; full says rows were left.
func readTokenFeed(ctx context.Context, q *accessdb.Queries, afterTxid int64) ([]feedRow, bool, error) {
	var out []feedRow
	after := accessdb.ReadAuthFeedParams{AfterTxid: afterTxid, AfterID: lastID(), RowLimit: feedPage}
	for range feedPages {
		page, err := q.ReadAuthFeed(ctx, after)
		if err != nil {
			return nil, false, err
		}
		for _, r := range page {
			org := r.OrganizationID
			out = append(out, feedRow{id: r.ID, txid: r.Txid, kind: r.Kind, org: &org, token: r.TokenID, holder: r.HolderID})
		}
		if len(page) < feedPage {
			return out, false, nil
		}
		last := page[len(page)-1]
		after.AfterTxid, after.AfterID = last.Txid, last.ID
	}
	return out, true, nil
}
