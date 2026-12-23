package access

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// The purposes of a host code.
const (
	purposeFirst    = "first_operator"
	purposeRecovery = "operator_recovery"
)

// IssueSetupCode makes the code that lets the first operator register a passkey, and returns its text, which the host's command
// prints and nothing else keeps: the row holds only its verifier. It voids the code that was live, and is refused once any
// operator exists (ErrOperatorExists). The issue is recorded in the installation's trail, as the system's.
func (s *Service) IssueSetupCode(ctx context.Context) (string, error) {
	return s.issue(ctx, purposeFirst, uuid.Nil, "")
}

// IssueRecoveryCode makes a code that lets the operator register a new passkey: the installation's way back when an operator has
// lost every passkey. reason says why, in 1 to 200 characters; it is recorded with the issue in the installation's trail.
func (s *Service) IssueRecoveryCode(ctx context.Context, operator uuid.UUID, reason string) (string, error) {
	if n := utf8.RuneCountInString(reason); n < 1 || n > 200 || !utf8.ValidString(reason) {
		return "", ErrReason
	}
	return s.issue(ctx, purposeRecovery, operator, reason)
}

func (s *Service) issue(ctx context.Context, purpose string, operator uuid.UUID, reason string) (string, error) {
	if err := s.Provision(ctx); err != nil {
		return "", err
	}
	id, err := newRowID()
	if err != nil {
		return "", err
	}
	secret, text, err := newTypedCode(id)
	if err != nil {
		return "", err
	}
	now := s.clock.Now()
	err = s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		q := accessdb.New(tx)
		if merr := mayIssue(ctx, q, purpose, operator); merr != nil {
			return nil, merr
		}
		sealed, serr := s.seal(ctx, tx, s.cols.code, id, verifier(purposeCode, secret))
		if serr != nil {
			return nil, serr
		}
		voided, verr := q.VoidLiveCodes(ctx, now)
		if verr != nil {
			return nil, verr
		}
		var who *uuid.UUID
		if operator != uuid.Nil {
			who = &operator
		}
		if ierr := q.InsertHostCode(ctx, accessdb.InsertHostCodeParams{ID: id, Purpose: purpose, OperatorID: who, VerifierSealed: sealed, ExpiresAt: now.Add(CodeLife)}); ierr != nil {
			return nil, ierr
		}
		facts := map[string]any{"code": id.String(), "purpose": purpose, "voided_live_code": voided > 0}
		if operator != uuid.Nil {
			facts["operator"] = operator.String()
			facts["reason"] = reason
		}
		return []directory.Entry{{Kind: KindCodeIssued, Facts: facts}}, nil
	})
	clear(secret)
	if err != nil {
		return "", err
	}
	return text, nil
}

// mayIssue says whether a code of the purpose may be issued: a first operator's while there is none, a recovery code for an
// operator that exists.
func mayIssue(ctx context.Context, q *accessdb.Queries, purpose string, operator uuid.UUID) error {
	n, err := q.CountOperators(ctx)
	switch {
	case err != nil:
		return err
	case purpose == purposeFirst && n > 0:
		return ErrOperatorExists
	case purpose == purposeRecovery:
		if _, err = q.GetOperator(ctx, operator); tenancy.IsNoRows(err) {
			return ErrNoOperator
		}
		return err
	}
	return nil
}

// redeemed is a code that was accepted: its id, its purpose and the operator a recovery code is for.
type redeemed struct {
	id       uuid.UUID
	purpose  string
	operator uuid.UUID
}

// checkCode checks a typed code against the live one, in the caller's transaction, which locks it. A wrong code counts a try,
// never voids the code, and returns its entry to record with errRefused; a try beyond what triesAllowed allows by now is not
// compared and returns errRefused alone. A code that is not live, has expired, or is for the
// first operator once an operator exists is refused with nothing to count.
func (s *Service) checkCode(ctx context.Context, tx tenancy.Tx, typed string) (redeemed, []directory.Entry, error) {
	q := accessdb.New(tx)
	now := s.clock.Now()
	codeID, secret, ok := parseTypedCode(typed)
	row, err := q.GetLiveCode(ctx)
	if tenancy.IsNoRows(err) {
		return redeemed{}, nil, errRefused
	}
	if err != nil {
		return redeemed{}, nil, err
	}
	if !ok || codeID != row.ID {
		// Not a try of this code: it spends nothing of the code's, so junk from anywhere cannot keep the holder from using it.
		return redeemed{}, nil, errRefused
	}
	if int64(row.Attempts) >= triesAllowed(row.ExpiresAt.Add(-CodeLife), now) {
		// The cell has compared all the tries it may by now: this one is not compared, the code stays live, and the refusal is
		// counted with the other refused steps.
		return redeemed{}, nil, errRefused
	}
	plain, err := s.open(ctx, tx, s.cols.code, row.ID, row.VerifierSealed)
	if err != nil {
		return redeemed{}, nil, err
	}
	if !sameVerifier(verifier(purposeCode, secret), plain) {
		if err = q.CountAttempt(ctx, row.ID); err != nil {
			return redeemed{}, nil, err
		}
		tries := int64(row.Attempts) + 1
		return redeemed{}, []directory.Entry{{Kind: KindCodeRefused, Facts: map[string]any{"code": row.ID.String(), "attempts": tries}}}, errRefused
	}
	if !now.Before(row.ExpiresAt) {
		return redeemed{}, nil, errRefused
	}
	r := redeemed{id: row.ID, purpose: row.Purpose}
	if row.OperatorID != nil {
		r.operator = *row.OperatorID
	}
	if row.Purpose == purposeFirst {
		n, cerr := q.CountOperators(ctx)
		if cerr != nil {
			return redeemed{}, nil, cerr
		}
		if n > 0 {
			return redeemed{}, nil, errRefused
		}
	}
	return r, nil, nil
}

// isRefusal says whether an error is a ceremony that failed rather than a failure of the server.
func isRefusal(err error) bool { return errors.Is(err, errRefused) }

// triesAllowed is how many tries of a code issued at issued the cell compares by now: CodeTriesBurst, and one more for every
// CodeTryEvery since.
func triesAllowed(issued, now time.Time) int64 {
	if now.Before(issued) {
		return CodeTriesBurst
	}
	return CodeTriesBurst + int64(now.Sub(issued)/CodeTryEvery)
}
