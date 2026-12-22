package access

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// The reasons a session ends.
const (
	endSignedOut = "signed_out"
	endRevoked   = "revoked"
	endRotated   = "rotated"
	endRecovery  = "recovery"
)

// The kinds of row of the feed.
const (
	feedSession  = "session_ended"
	feedOperator = "operator_sessions_ended"
)

// started is a session that started in a transaction: the cookie's token and the entries to record.
type started struct {
	token   string
	entries []directory.Entry
}

// startSession starts a session of the operator, whose passkey was asserted now, in the caller's transaction. old is the token
// of a session the browser already held: when it is a live session, it ends, so a sign-in never keeps an id the browser had
// before it (rotation).
func (s *Service) startSession(ctx context.Context, tx tenancy.Tx, operator uuid.UUID, now time.Time, old string) (started, error) {
	var out started
	if id, secret, ok := parseToken(old); ok {
		row, err := accessdb.New(tx).GetSession(ctx, id)
		switch {
		case tenancy.IsNoRows(err):
		case err != nil:
			return started{}, err
		case row.EndedAt == nil:
			plain, oerr := s.open(ctx, tx, s.cols.session, row.ID, row.VerifierSealed)
			if oerr != nil {
				return started{}, oerr
			}
			if sameVerifier(verifier(purposeSession, secret), plain) {
				if err = s.endOne(ctx, tx, row.OperatorID, row.ID, endRotated); err != nil {
					return started{}, err
				}
				out.entries = append(out.entries, directory.Entry{Kind: KindSessionEnded, Operator: row.OperatorID, Facts: map[string]any{"session": row.ID.String(), "reason": endRotated}})
			}
		}
	}
	id, secret, token, err := newToken()
	if err != nil {
		return started{}, err
	}
	sealed, err := s.seal(ctx, tx, s.cols.session, id, verifier(purposeSession, secret))
	clear(secret)
	if err != nil {
		return started{}, err
	}
	err = accessdb.New(tx).InsertSession(ctx, accessdb.InsertSessionParams{
		ID: id, OperatorID: operator, VerifierSealed: sealed, AuthenticatedAt: now, CreatedAt: now, ExpiresAt: now.Add(SessionLife),
	})
	if err != nil {
		return started{}, err
	}
	s.fallback.good(id) // a new session is read before a stranger's guess
	out.token = token
	out.entries = append(out.entries, directory.Entry{Kind: KindSessionStarted, Operator: operator, Facts: map[string]any{"session": id.String()}})
	return out, nil
}

// endOne ends a session of the operator and writes the row of the feed that tells every server, in the caller's transaction. A
// session that has ended, or is another operator's, is ErrNotFound.
func (s *Service) endOne(ctx context.Context, tx tenancy.Tx, operator, session uuid.UUID, reason string) error {
	q := accessdb.New(tx)
	n, err := q.EndSession(ctx, accessdb.EndSessionParams{ID: session, OperatorID: operator, Now: s.clock.Now(), Reason: reason})
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	row, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if err = q.InsertFeedRow(ctx, accessdb.InsertFeedRowParams{ID: row, Kind: feedSession, SessionID: &session}); err != nil {
		return err
	}
	s.cache.dropSession(session)
	return nil
}

// endAll ends every session of the operator but keep (the nil id keeps none) and writes the row of the feed, in the caller's
// transaction. It returns how many ended.
func (s *Service) endAll(ctx context.Context, tx tenancy.Tx, operator, keep uuid.UUID, reason string) (int64, error) {
	q := accessdb.New(tx)
	n, err := q.EndOperatorSessions(ctx, accessdb.EndOperatorSessionsParams{OperatorID: operator, Keep: keep, Now: s.clock.Now(), Reason: reason})
	if err != nil {
		return 0, err
	}
	row, err := uuid.NewV7()
	if err != nil {
		return 0, err
	}
	if err = q.InsertFeedRow(ctx, accessdb.InsertFeedRowParams{ID: row, Kind: feedOperator, OperatorID: &operator}); err != nil {
		return 0, err
	}
	if keep == uuid.Nil {
		s.cache.dropOperator(operator)
	}
	return n, nil
}

// SignOut ends the caller's session.
func (s *Service) SignOut(ctx context.Context, operator, session uuid.UUID) error {
	return s.byOperator(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		if err := s.endOne(ctx, tx, operator, session, endSignedOut); err != nil {
			return nil, err
		}
		return []directory.Entry{{Kind: KindSessionEnded, Operator: operator, Facts: map[string]any{"session": session.String(), "reason": endSignedOut}}}, nil
	})
}

// Revoke ends a session of the caller, which may be the one it calls from. A session of another operator is ErrNotFound, the
// same as one that does not exist.
func (s *Service) Revoke(ctx context.Context, operator, session uuid.UUID) error {
	return s.byOperator(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		if err := s.endOne(ctx, tx, operator, session, endRevoked); err != nil {
			return nil, err
		}
		return []directory.Entry{{Kind: KindSessionRevoked, Operator: operator, Facts: map[string]any{"session": session.String()}}}, nil
	})
}

// SessionInfo is a session as its operator sees it: never its secret.
type SessionInfo struct {
	ID              uuid.UUID
	Current         bool
	AuthenticatedAt time.Time
	CreatedAt       time.Time
	ExpiresAt       time.Time
	LastSeenAt      time.Time
}

// Sessions lists the caller's sessions that have not ended, newest first.
func (s *Service) Sessions(ctx context.Context, operator, current uuid.UUID) ([]SessionInfo, error) {
	now := s.clock.Now()
	var out []SessionInfo
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		rows, err := accessdb.New(tx).ListSessions(ctx, accessdb.ListSessionsParams{OperatorID: operator, Now: now, IdleSince: now.Add(-SessionIdle - seenEvery)})
		if err != nil {
			return err
		}
		out = make([]SessionInfo, 0, len(rows))
		for _, r := range rows {
			out = append(out, SessionInfo{ID: r.ID, Current: r.ID == current, AuthenticatedAt: r.AuthenticatedAt, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, LastSeenAt: r.LastSeenAt})
		}
		return nil
	})
	return out, err
}

// PasskeyInfo is a passkey as its operator sees it: never its key or credential id.
type PasskeyInfo struct {
	ID             uuid.UUID
	Algorithm      int64
	AAGUID         uuid.UUID
	BackupEligible bool
	BackedUp       bool
	CreatedAt      time.Time
	LastUsedAt     *time.Time
}

// Passkeys lists the caller's passkeys.
func (s *Service) Passkeys(ctx context.Context, operator uuid.UUID) ([]PasskeyInfo, error) {
	var out []PasskeyInfo
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		rows, err := accessdb.New(tx).ListKeys(ctx, operator)
		if err != nil {
			return err
		}
		out = make([]PasskeyInfo, 0, len(rows))
		for _, r := range rows {
			out = append(out, PasskeyInfo{ID: r.ID, Algorithm: int64(r.Algorithm), AAGUID: r.Aaguid, BackupEligible: r.IsBackupEligible, BackedUp: r.IsBackedUp, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt})
		}
		return nil
	})
	return out, err
}

// Installation is the state of the installation as an operator sees it.
type Installation struct {
	Cell      string
	Operators int64
}

// State reads the state of the installation.
func (s *Service) State(ctx context.Context) (Installation, error) {
	out := Installation{Cell: s.cell}
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		n, err := accessdb.New(tx).CountOperators(ctx)
		out.Operators = n
		return err
	})
	return out, err
}

// HasOperator says whether the installation has an operator.
func (s *Service) HasOperator(ctx context.Context) (bool, error) {
	st, err := s.State(ctx)
	return st.Operators > 0, err
}

// errSessionGone is a session that cannot be used: unknown, ended, expired, idle, or its operator not active.
var errSessionGone = errors.New("access: the session cannot be used")
