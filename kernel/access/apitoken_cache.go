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
	org       uuid.UUID
	id        uuid.UUID
	holder    TokenHolder
	role      string
	prefix    string
	verifier  []byte
	expiresAt time.Time
	revoked   bool
	// readAt is the server's time when the token was read from the database.
	readAt time.Time
}

// token returns a token the memory holds, while the memory is trusted and the token was read less than maxAge ago.
func (c *cache) token(id uuid.UUID) (tokenEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.tokens[id]
	now := c.clock.Now()
	if !ok || !c.trustedLocked(now) || now.Before(e.readAt) || now.Sub(e.readAt) >= maxAge {
		return tokenEntry{}, false
	}
	return *e, true
}

// tokenEnded says whether the feed said the token ended: it is refused without a read.
func (c *cache) tokenEnded(id uuid.UUID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, gone := c.endedTokens[id]
	return gone
}

// putToken keeps a token read from the database, unless the memory was emptied or a holder's tokens ended since the read began, or
// the feed said the token ended.
func (c *cache) putToken(e tokenEntry, epoch uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch != c.epoch {
		return
	}
	if _, gone := c.endedTokens[e.id]; gone {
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

// dropToken forgets a token this server ended, until the feed tells it again: it is read again, and the database decides.
func (c *cache) dropToken(id uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.tokens, id)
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
// expired or was revoked, one that does not exist and one of an Organization that does not exist or is being deleted, all the same;
// any other error is the server's (ErrBusy when the memory cannot answer and no place is free to read). A text that is no token
// costs no read; any other costs the hash of the secret, and one read of the Organization's row of the token and one use of its key
// unless the memory holds the token.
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
	e, err := s.token(ctx, p)
	switch {
	case errors.Is(err, errTokenRefused):
		sameVerifier(got, s.dummyVerifier)
		return tokenEntry{}, errTokenRefused
	case err != nil:
		return tokenEntry{}, err
	}
	// Both are always computed, so a token of the wrong prefix costs what a wrong secret does.
	matches, kind := sameVerifier(got, e.verifier), e.prefix == p.prefix
	if !matches || !kind || e.revoked || !s.clock.Now().Before(e.expiresAt) {
		return tokenEntry{}, errTokenRefused
	}
	return e, nil
}

// token finds a token: in memory while it is trusted and young, else in the database through the capped reads. A token that is not
// there, or whose Organization is not, is errTokenRefused after the work of one that is: an existing Organization seals a verifier
// no token has with its key, as opening a token's verifier does.
func (s *Service) token(ctx context.Context, p parsedToken) (tokenEntry, error) {
	if e, ok := s.cache.token(p.id); ok {
		return e, nil
	}
	release, ok := s.fallback.take(ctx)
	if !ok {
		return tokenEntry{}, ErrBusy
	}
	defer release()
	epoch := s.cache.begin()
	readAt := s.clock.Now()
	var e tokenEntry
	err := s.door.Org(ctx, p.org, true, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		row, err := tokendb.New(tx).GetToken(ctx, tokendb.GetTokenParams{OrgID: p.org, ID: p.id})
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
			org: p.org, id: row.ID, holder: TokenHolder{Kind: row.HolderKind, ID: row.HolderID}, role: row.Role, prefix: row.Scheme + "_",
			verifier: plain, expiresAt: row.ExpiresAt, revoked: row.RevokedAt != nil, readAt: readAt,
		}
		return nil
	})
	if errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrGone) || errors.Is(err, tenancy.ErrNoScope) {
		// No key was used for an Organization that does not exist: the residual of this answer is told in the design of tokens.
		return tokenEntry{}, errTokenRefused
	}
	if err != nil {
		return tokenEntry{}, err
	}
	s.cache.putToken(e, epoch)
	return e, nil
}

// sealToken and openToken seal and open a token's verifier under the Organization's key for the row of the token.
func (s *Service) sealToken(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, row uuid.UUID, plain []byte) (crypt.Sealed, error) {
	if s.tokenCrypt != nil {
		s.tokenCrypt("seal")
	}
	return s.keys.Seal(ctx, tx, scope, s.cols.apiToken, row, plain)
}

func (s *Service) openToken(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, row uuid.UUID, sealed crypt.Sealed) ([]byte, error) {
	if s.tokenCrypt != nil {
		s.tokenCrypt("open")
	}
	return s.keys.Open(ctx, tx, scope, s.cols.apiToken, row, sealed)
}

// readTokenFeed reads the tokens' feed from the key on, at most feedPages pages; full says rows were left.
func readTokenFeed(ctx context.Context, q *accessdb.Queries, afterTxid int64) ([]feedRow, bool, error) {
	var out []feedRow
	after := accessdb.ReadTokenFeedParams{AfterTxid: afterTxid, AfterID: lastID(), RowLimit: feedPage}
	for range feedPages {
		page, err := q.ReadTokenFeed(ctx, after)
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
