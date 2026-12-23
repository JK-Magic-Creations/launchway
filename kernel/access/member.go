package access

import (
	"context"
	"errors"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// personCeremony is what a person's ceremony is started with.
type personCeremony struct {
	kind                           string
	session, org, invitation, code uuid.UUID
	handle                         []byte
}

// personCeremonyRow is a person's ceremony that was taken: used once, by the browser or the session it is bound to.
type personCeremonyRow struct {
	id, org, invitation, code uuid.UUID
	challenge, handle         []byte
	spend                     spendFunc
}

// newPersonCeremony starts a person's ceremony in the caller's transaction and returns its id, its challenge and, for one bound
// to a browser, the cookie's token.
func (s *Service) newPersonCeremony(ctx context.Context, tx tenancy.Tx, c personCeremony) (uuid.UUID, []byte, string, error) {
	id, err := newRowID()
	if err != nil {
		return uuid.Nil, nil, "", err
	}
	challenge, err := newSecret(challengeBytes)
	if err != nil {
		return uuid.Nil, nil, "", err
	}
	if c.session == uuid.Nil {
		// Nobody is signed in: the cookie holds the ceremony and no row is written.
		cookie, cerr := s.carry(id, carried{Kind: c.kind, Challenge: challenge, Handle: c.handle, Org: c.org, Invite: c.invitation, Code: c.code},
			func(plain []byte) (crypt.Sealed, error) { return s.seal(ctx, tx, s.cols.personCeremony, id, plain) })
		return id, challenge, cookie, cerr
	}
	p := accessdb.InsertPersonCeremonyParams{ID: id, Kind: c.kind, Challenge: challenge, ExpiresAt: s.clock.Now().Add(CeremonyLife), SessionID: &c.session}
	if c.handle != nil {
		if p.HandleSealed, err = s.seal(ctx, tx, s.cols.personCeremonyHandle, id, c.handle); err != nil {
			return uuid.Nil, nil, "", err
		}
	}
	for _, v := range []struct {
		id *uuid.UUID
		to **uuid.UUID
	}{{&c.org, &p.OrganizationID}, {&c.invitation, &p.InvitationID}, {&c.code, &p.CodeID}} {
		if *v.id != uuid.Nil {
			*v.to = v.id
		}
	}
	return id, challenge, "", accessdb.New(tx).InsertPersonCeremony(ctx, p)
}

// takePersonCeremony finds the ceremony the browser's cookie (or the session) names, checks its binding, kind and time, and uses
// it in a transaction of its own: whatever happens after, it is never used again. Any failure is errRefused.
func (s *Service) takePersonCeremony(ctx context.Context, kind, cookie string, session uuid.UUID, ceremony ...uuid.UUID) (personCeremonyRow, error) {
	if isCarried(cookie) {
		return s.openPersonCeremony(ctx, kind, cookie)
	}
	var id uuid.UUID
	var secret []byte
	if cookie != "" {
		var ok bool
		if id, secret, ok = parseToken(cookie); !ok {
			return personCeremonyRow{}, errRefused
		}
	} else if len(ceremony) == 1 {
		id = ceremony[0]
	}
	var out personCeremonyRow
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		var terr error
		out, terr = s.takeIn(ctx, tx, kind, id, cookie != "", secret, session)
		return terr
	})
	if errors.Is(err, errUsed) {
		return personCeremonyRow{}, errRefused
	}
	return out, err
}

// openPersonCeremony reads a person's ceremony its cookie holds, as openCeremony reads an operator's.
func (s *Service) openPersonCeremony(ctx context.Context, kind, cookie string) (personCeremonyRow, error) {
	var out personCeremonyRow
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		id, c, err := s.uncarry(cookie, func(id uuid.UUID, sealed crypt.Sealed) ([]byte, error) {
			return s.open(ctx, tx, s.cols.personCeremony, id, sealed)
		})
		if err != nil {
			return err
		}
		if c.Kind != kind {
			return errRefused
		}
		p := accessdb.SpendPersonCeremonyParams{ID: id, Kind: c.Kind, Challenge: c.Challenge, ExpiresAt: time.UnixMilli(c.Expires)}
		if p.BindingSealed, err = s.seal(ctx, tx, s.cols.personCeremony, id, verifier(purposeCeremony, []byte(cookie))); err != nil {
			return err
		}
		if c.Handle != nil {
			if p.HandleSealed, err = s.seal(ctx, tx, s.cols.personCeremonyHandle, id, c.Handle); err != nil {
				return err
			}
		}
		for _, v := range []struct {
			id *uuid.UUID
			to **uuid.UUID
		}{{&c.Org, &p.OrganizationID}, {&c.Invite, &p.InvitationID}, {&c.Code, &p.CodeID}} {
			if *v.id != uuid.Nil {
				*v.to = v.id
			}
		}
		out = personCeremonyRow{id: id, org: c.Org, invitation: c.Invite, code: c.Code, challenge: c.Challenge, handle: c.Handle,
			spend: func(ctx context.Context, tx tenancy.Tx) error {
				now := s.clock.Now()
				p.UsedAt = &now
				return spent(accessdb.New(tx).SpendPersonCeremony(ctx, p))
			}}
		return nil
	})
	return out, err
}

// takeIn checks and uses a person's ceremony in the caller's transaction. A ceremony bound to a browser is checked against the
// cookie's secret, one bound to a session against the session.
func (s *Service) takeIn(ctx context.Context, tx tenancy.Tx, kind string, id uuid.UUID, byCookie bool, secret []byte, session uuid.UUID) (personCeremonyRow, error) {
	q := accessdb.New(tx)
	row, err := q.GetPersonCeremony(ctx, id)
	if tenancy.IsNoRows(err) {
		return personCeremonyRow{}, errRefused
	}
	if err != nil {
		return personCeremonyRow{}, err
	}
	if err = s.bound(ctx, tx, row, byCookie, secret, session); err != nil {
		return personCeremonyRow{}, err
	}
	now := s.clock.Now()
	if n, uerr := q.UsePersonCeremony(ctx, accessdb.UsePersonCeremonyParams{ID: row.ID, Now: now}); uerr != nil || n != 1 {
		return personCeremonyRow{}, errors.Join(errRefused, uerr)
	}
	if row.Kind != kind || !now.Before(row.ExpiresAt) {
		return personCeremonyRow{}, errUsed
	}
	out := personCeremonyRow{id: row.ID, challenge: row.Challenge, org: valueOf(row.OrganizationID), invitation: valueOf(row.InvitationID), code: valueOf(row.CodeID), spend: spentAlready}
	if !row.HandleSealed.IsZero() {
		if out.handle, err = s.open(ctx, tx, s.cols.personCeremonyHandle, row.ID, row.HandleSealed); err != nil {
			return personCeremonyRow{}, err
		}
	}
	return out, nil
}

// bound checks that a ceremony is the one the browser's cookie or the caller's session holds.
func (s *Service) bound(ctx context.Context, tx tenancy.Tx, row accessdb.GetPersonCeremonyRow, byCookie bool, secret []byte, session uuid.UUID) error {
	if !byCookie {
		if row.SessionID == nil || session == uuid.Nil || *row.SessionID != session {
			return errRefused
		}
		return nil
	}
	if row.BindingSealed.IsZero() {
		return errRefused
	}
	plain, err := s.open(ctx, tx, s.cols.personCeremony, row.ID, row.BindingSealed)
	if err != nil {
		return err
	}
	if !sameVerifier(verifier(purposeCeremony, secret), plain) {
		return errRefused
	}
	return nil
}

func valueOf(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

// The reasons a host gives for a person's recovery code: a closed list, so the trail holds no words about a person. A note in the
// host's own words, when one is given, is kept sealed with the code and goes when the code does.
const (
	RecoveryLostPasskeys       = "lost_passkeys"
	RecoveryCompromisedPasskey = "compromised_passkey"
	RecoveryOther              = "other"
)

// RecoveryReasons lists the reasons a person's recovery code takes.
func RecoveryReasons() []string {
	return []string{RecoveryLostPasskeys, RecoveryCompromisedPasskey, RecoveryOther}
}

// IssuePersonRecoveryCode makes a code that lets the person who is the member of the Organization register a new passkey: the
// way back for a person who lost every passkey on an installation with no other way to reach them. reason is one of
// RecoveryReasons; note, which may be empty, is at most 200 characters, sealed. The code voids the person's earlier live code
// only: each person has their own. The issue is recorded in the installation's trail, as the system's; the code's use is
// recorded in the ledger of every Organization the person is a member of.
func (s *Service) IssuePersonRecoveryCode(ctx context.Context, org, member uuid.UUID, reason, note string) (string, error) {
	if n := utf8.RuneCountInString(note); !slices.Contains(RecoveryReasons(), reason) || n > 200 || !utf8.ValidString(note) {
		return "", ErrReason
	}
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
	defer clear(secret)
	now := s.clock.Now()
	err = s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		q := accessdb.New(tx)
		person, gerr := q.GetMember(ctx, accessdb.GetMemberParams{OrganizationID: org, MemberID: member})
		if tenancy.IsNoRows(gerr) {
			return nil, ErrNoMember
		}
		if gerr != nil {
			return nil, gerr
		}
		sealed, serr := s.seal(ctx, tx, s.cols.personCode, id, verifier(purposePersonCode, secret))
		if serr != nil {
			return nil, serr
		}
		var sealedNote crypt.Sealed
		if note != "" {
			if sealedNote, serr = s.seal(ctx, tx, s.cols.personCodeNote, id, []byte(note)); serr != nil {
				return nil, serr
			}
		}
		voided, verr := q.VoidLivePersonCodes(ctx, accessdb.VoidLivePersonCodesParams{PersonID: person, Now: now})
		if verr != nil {
			return nil, verr
		}
		if ierr := q.InsertPersonCode(ctx, accessdb.InsertPersonCodeParams{ID: id, PersonID: person, OrganizationID: org, VerifierSealed: sealed, ExpiresAt: now.Add(CodeLife), Reason: reason, NoteSealed: sealedNote}); ierr != nil {
			return nil, ierr
		}
		return []directory.Entry{{Kind: KindCodeIssued, Facts: map[string]any{
			"code": id.String(), "purpose": purposePersonRecall, "organization": org.String(), "member": member.String(), "reason": reason, "voided_live_code": voided > 0,
		}}}, nil
	})
	if err != nil {
		return "", err
	}
	return text, nil
}

// StartMemberRecovery checks a person's recovery code and starts the registration of the person's new passkey, bound to the
// browser. A try counts against its address and, when wrong, against the code, which it never voids.
func (s *Service) StartMemberRecovery(ctx context.Context, address, typed string) (Started, error) {
	of := ""
	if id, _, ok := parseTypedCode(typed); ok {
		of = id.String()
	}
	if !s.codeTries.take(address, of, s.clock.Now()) {
		s.refuse(ctx, "member_recovery_start")
		return Started{}, errRefused
	}
	var out Started
	var refusedErr error
	err := s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		st, entries, refused, rerr := s.recoveryIn(ctx, tx, typed)
		out, refusedErr = st, refused
		return entries, rerr
	})
	if err == nil && refusedErr != nil {
		err = refusedErr
	}
	if isRefusal(err) {
		s.refuse(ctx, "member_recovery_start")
	}
	return out, err
}

// recoveryIn checks the live code of a person in the caller's transaction. A wrong one is counted and refused: the refusal comes
// back apart from the error, with the entry that records it, so the count commits. A right one starts the registration.
func (s *Service) recoveryIn(ctx context.Context, tx tenancy.Tx, typed string) (st Started, entries []directory.Entry, refused, err error) {
	q := accessdb.New(tx)
	codeID, secret, ok := parseTypedCode(typed)
	if !ok {
		return Started{}, nil, nil, errRefused
	}
	row, err := q.GetLivePersonCode(ctx, codeID)
	if tenancy.IsNoRows(err) {
		// The same work with the directory's key as a code that exists: whether an id is a live code is not told by the time.
		sameVerifier(verifier(purposePersonCode, secret), s.dummyVerifier)
		return Started{}, nil, nil, errRefused
	}
	if err != nil {
		return Started{}, nil, nil, err
	}
	now := s.clock.Now()
	if int64(row.Attempts) >= triesAllowed(row.ExpiresAt.Add(-CodeLife), now) {
		return Started{}, nil, nil, errRefused
	}
	plain, err := s.open(ctx, tx, s.cols.personCode, row.ID, row.VerifierSealed)
	if err != nil {
		return Started{}, nil, nil, err
	}
	if !sameVerifier(verifier(purposePersonCode, secret), plain) {
		if err = q.CountPersonCodeAttempt(ctx, row.ID); err != nil {
			return Started{}, nil, nil, err
		}
		return Started{}, []directory.Entry{{Kind: KindCodeRefused, Facts: map[string]any{"code": row.ID.String(), "attempts": int64(row.Attempts) + 1}}}, errRefused, nil
	}
	if !now.Before(row.ExpiresAt) {
		return Started{}, nil, nil, errRefused
	}
	handle, err := s.personHandle(ctx, tx, row.PersonID)
	if err != nil {
		return Started{}, nil, nil, err
	}
	id, challenge, cookie, err := s.newPersonCeremony(ctx, tx, personCeremony{kind: personRecover, org: row.OrganizationID, code: row.ID, handle: handle})
	if err != nil {
		return Started{}, nil, nil, err
	}
	o := s.creationOptions(challenge, handle, nil)
	o.User.Name, o.User.DisplayName = "member", "Launchway member"
	return Started{Ceremony: id, Cookie: cookie, Create: &o}, []directory.Entry{{Kind: KindCodeAccepted, Facts: map[string]any{"code": row.ID.String(), "purpose": purposePersonRecall}}}, nil, nil
}

// FinishMemberRecovery verifies the registration of a recovery the browser's cookie names and, in one transaction of the
// Organization, uses the code, removes every passkey the person had, ends every session of the person (in any Organization),
// stores the new passkey and starts a session of the member. The removal comes first: a sign-in in flight holds its passkey's
// row, so the removal waits for it, and the end of the sessions then sees the session it started.
func (s *Service) FinishMemberRecovery(ctx context.Context, cookie string, reg RegistrationJSON, old string) (string, error) {
	c, err := s.takePersonCeremony(ctx, personRecover, cookie, uuid.Nil)
	var token string
	if err == nil {
		token, err = s.recoverMember(ctx, c, reg, old)
	}
	if isRefusal(err) {
		s.refuse(ctx, "member_recovery_finish")
	}
	return token, err
}

func (s *Service) recoverMember(ctx context.Context, c personCeremonyRow, reg RegistrationJSON, old string) (string, error) {
	cred, err := s.verifyRegistration(c.challenge, reg)
	if err != nil {
		return "", err
	}
	var token string
	err = s.inOrg(ctx, c.org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		if serr := c.spend(ctx, tx); serr != nil {
			return ctx, nil, serr
		}
		member, st, entries, rerr := s.recoverIn(ctx, tx, c, cred, old)
		token = st.token
		return asMember(ctx, member, st.session), entries, rerr
	}, sessionStart())
	return token, gone(err)
}

// recoverIn uses the code, removes the person's passkeys, ends their sessions, stores the new passkey and starts a session of the
// member, in the transaction of the Organization.
func (s *Service) recoverIn(ctx context.Context, tx tenancy.Tx, c personCeremonyRow, cred webauthn.Credential, old string) (uuid.UUID, personStarted, []entry.Entry, error) {
	q := accessdb.New(tx)
	now := s.clock.Now()
	row, err := q.GetLivePersonCode(ctx, c.code)
	if err != nil {
		return uuid.Nil, personStarted{}, nil, errors.Join(errRefused, err)
	}
	if n, uerr := q.UsePersonCode(ctx, accessdb.UsePersonCodeParams{ID: c.code, Now: now}); uerr != nil || n != 1 {
		return uuid.Nil, personStarted{}, nil, errors.Join(errRefused, uerr)
	}
	person := row.PersonID
	if err = lockCookiePerson(ctx, tx, old); err != nil {
		return uuid.Nil, personStarted{}, nil, err
	}
	if _, err = q.LockPerson(ctx, person); err != nil {
		return uuid.Nil, personStarted{}, nil, errors.Join(errRefused, err)
	}
	removed, err := q.DeletePersonKeys(ctx, person)
	if err != nil {
		return uuid.Nil, personStarted{}, nil, err
	}
	// A recovery is for a person who has lost control of their sign-in: the SSH keys go with the passkeys, so that a key that was
	// copied cannot reach Git after it.
	sshGone, err := q.DeletePersonSSHKeys(ctx, person)
	if err != nil {
		return uuid.Nil, personStarted{}, nil, err
	}
	ended, err := s.endPersonSessions(ctx, tx, person, endRecovery)
	if err != nil {
		return uuid.Nil, personStarted{}, nil, err
	}
	added, err := addPersonPasskey(ctx, tx, person, cred)
	if err != nil {
		return uuid.Nil, personStarted{}, nil, err
	}
	member, err := memberOf(ctx, tx, person, c.org)
	if err != nil {
		return uuid.Nil, personStarted{}, nil, err
	}
	unlinked, err := s.recoverIdentities(ctx, tx, c.org, person, member)
	if err != nil {
		return uuid.Nil, personStarted{}, nil, err
	}
	// Delegations of other Organizations end by the time of the recovery, which every use of one asks about.
	delegations, err := s.endDelegationsOf(ctx, tx, c.org, member)
	if err != nil {
		return uuid.Nil, personStarted{}, nil, err
	}
	st, err := s.startPersonSession(ctx, tx, person, c.org, member, now, old)
	if err != nil {
		return uuid.Nil, personStarted{}, nil, err
	}
	if err = s.noticeElsewhere(ctx, tx, person, c.org, int64(len(removed)), int64(len(sshGone)), ended); err != nil {
		return uuid.Nil, personStarted{}, nil, err
	}
	recovered := entry.Entry{Kind: KindMemberRecovered, Target: memberRef(member), Facts: recoveryFacts(int64(len(removed)), int64(len(sshGone)), ended[c.org])}
	return member, st, slices.Concat([]entry.Entry{recovered, withTarget(added, memberRef(member))}, delegations, unlinked, st.entries), nil
}

// recoveryFacts are the facts of a recovery in one Organization's ledger: the passkeys removed, which signed in to every
// Organization of the person, and the sessions that ended in that Organization only, so no ledger learns of the others.
func recoveryFacts(removed, sshRemoved, ended int64) map[string]any {
	return map[string]any{"passkeys_removed": removed, "ssh_keys_removed": sshRemoved, "sessions_ended": ended}
}

// noticeElsewhere queues, in the recovery's transaction, the recovery for the ledger of every other Organization the person is a
// member of: each names the member by that Organization's own member id, counts the sessions that ended there, and says nothing of
// the person, of the Organization the code was for, or of any other.
func (s *Service) noticeElsewhere(ctx context.Context, tx tenancy.Tx, person, here uuid.UUID, removed, sshRemoved int64, ended map[uuid.UUID]int64) error {
	ms, err := accessdb.New(tx).ListPersonMemberships(ctx, person)
	if err != nil {
		return err
	}
	for _, m := range ms {
		if m.OrganizationID == here {
			continue
		}
		if err = s.Notify(ctx, tx, Notice{Org: m.OrganizationID, Kind: KindMemberRecovered, Target: memberRef(m.MemberID), Facts: recoveryFacts(removed, sshRemoved, ended[m.OrganizationID])}); err != nil {
			return err
		}
	}
	return nil
}

// Member is the caller as a member of an Organization: who, in which Organization, in which session. Provider is the connection whose
// word their last proof was, the zero id for a passkey.
type Member struct {
	Person, Org, Member, Session, Provider uuid.UUID
	AuthTime                               time.Time
}

// ErrPasskeyProof says that the change asks for the proof of a passkey, and the caller's last proof was a provider's word.
var ErrPasskeyProof = errors.New("access: the change needs the proof of a passkey")

// provedByPasskey refuses (ErrPasskeyProof) a caller whose last proof was a provider's word. A person is one in every Organization, and
// whoever runs a provider of one of them can speak for its members: what lets the person in elsewhere, or after the provider was turned
// off, is changed by the person alone.
func (m Member) provedByPasskey() error {
	if m.Provider != uuid.Nil {
		return ErrPasskeyProof
	}
	return nil
}

// mayAddWayIn is provedByPasskey, with one way out for a person who has no passkey to use: while they belong to this one Organization,
// whose provider let them in, its word is enough for their first one. The connection is held, so one that was turned off a moment ago,
// which a session in memory does not know yet, adds none.
func (m Member) mayAddWayIn(ctx context.Context, tx tenancy.Tx) error {
	if m.Provider == uuid.Nil {
		return nil
	}
	if err := holdConnection(ctx, tx, m.Org, m.Provider); err != nil {
		return err
	}
	q := accessdb.New(tx)
	n, err := q.CountPersonKeys(ctx, m.Person)
	if err != nil {
		return err
	}
	in, err := q.ListPersonMemberships(ctx, m.Person)
	if err != nil {
		return err
	}
	if n > 0 || len(in) != 1 || in[0].OrganizationID != m.Org {
		return ErrPasskeyProof
	}
	return nil
}

// checkWayIn is mayAddWayIn before a ceremony, in a transaction of the Organization. What ends the ceremony checks it again.
func (s *Service) checkWayIn(ctx context.Context, m Member) error {
	return s.door.Org(ctx, m.Org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error { return m.mayAddWayIn(ctx, tx) })
}

// memberOfCall is the member a person's session makes the caller: read from the session (memory or database).
func (s *Service) memberOfCall(ctx context.Context, session uuid.UUID) (Member, error) {
	e, err := s.session(ctx, session, true)
	if err != nil {
		return Member{}, err
	}
	return Member{Person: e.operator, Org: e.org, Member: e.member, Session: session, Provider: e.provider, AuthTime: e.authAt}, nil
}

// SignOutMember ends the caller's session.
func (s *Service) SignOutMember(ctx context.Context, m Member) error {
	return s.byMember(ctx, m, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		if err := s.endPersonSession(ctx, tx, m.Person, m.Session, endSignedOut); err != nil {
			return ctx, nil, err
		}
		return ctx, []entry.Entry{{Kind: KindMemberSessionEnded, Target: memberRef(m.Member), Facts: map[string]any{"session": m.Session, "reason": endSignedOut}}}, nil
	})
}

// RevokeMemberSession ends a session of the caller in the same Organization, which may be the one it calls from. A session of
// another person, or bound to another Organization, is ErrNotFound.
func (s *Service) RevokeMemberSession(ctx context.Context, m Member, session uuid.UUID) error {
	return s.byMember(ctx, m, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		row, err := accessdb.New(tx).GetPersonSession(ctx, session)
		if tenancy.IsNoRows(err) || err == nil && (row.PersonID != m.Person || row.OrganizationID != m.Org) {
			return ctx, nil, ErrNotFound
		}
		if err != nil {
			return ctx, nil, err
		}
		if err = s.endPersonSession(ctx, tx, m.Person, session, endRevoked); err != nil {
			return ctx, nil, err
		}
		return ctx, []entry.Entry{{Kind: KindMemberSessionEnded, Target: memberRef(m.Member), Facts: map[string]any{"session": session, "reason": endRevoked}}}, nil
	})
}

// MemberSessions lists the caller's sessions in the same Organization that have not ended, newest first.
func (s *Service) MemberSessions(ctx context.Context, m Member) ([]SessionInfo, error) {
	now := s.clock.Now()
	var out []SessionInfo
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		rows, err := accessdb.New(tx).ListPersonSessions(ctx, accessdb.ListPersonSessionsParams{
			PersonID: m.Person, OrganizationID: m.Org, Now: now, IdleSince: now.Add(-SessionIdle - seenEvery),
		})
		if err != nil {
			return err
		}
		out = make([]SessionInfo, 0, len(rows))
		for _, r := range rows {
			out = append(out, SessionInfo{ID: r.ID, Current: r.ID == m.Session, AuthenticatedAt: r.AuthenticatedAt, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, LastSeenAt: r.LastSeenAt})
		}
		return nil
	})
	return out, err
}

// MemberPasskeys lists the passkeys of the caller's person.
func (s *Service) MemberPasskeys(ctx context.Context, m Member) ([]PasskeyInfo, error) {
	var out []PasskeyInfo
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		rows, err := accessdb.New(tx).ListPersonKeys(ctx, m.Person)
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

// StartMemberStepUp starts a step-up of the caller's session: a passkey of the person, asked again.
func (s *Service) StartMemberStepUp(ctx context.Context, m Member) (Started, error) {
	var out Started
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		if err := s.holdSession(ctx, tx, uuid.Nil, m.Session); err != nil {
			return err
		}
		allow, err := accessdb.New(tx).ListPersonKeyIDs(ctx, m.Person)
		if err != nil {
			return err
		}
		id, challenge, _, err := s.newPersonCeremony(ctx, tx, personCeremony{kind: personStepUp, session: m.Session})
		if err != nil {
			return err
		}
		o := s.requestOptions(challenge, allow)
		out = Started{Ceremony: id, Request: &o}
		return nil
	})
	return out, err
}

// FinishMemberStepUp verifies the assertion of a step-up the caller's session started, ends that session and starts a new one
// whose passkey assertion is now, and returns its token.
func (s *Service) FinishMemberStepUp(ctx context.Context, m Member, ceremony uuid.UUID, a AssertionJSON) (string, error) {
	c, err := s.takePersonCeremony(ctx, personStepUp, "", m.Session, ceremony)
	if err != nil {
		return "", err
	}
	var token string
	err = s.byMember(ctx, m, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		if _, aerr := s.assertPerson(ctx, tx, c.challenge, a, m.Person); aerr != nil {
			return ctx, nil, aerr
		}
		basis, berr := s.basisOfStepUp(ctx, tx, m.Org, m.Session)
		if berr != nil {
			return ctx, nil, berr
		}
		if eerr := s.endPersonSession(ctx, tx, m.Person, m.Session, endRotated); eerr != nil {
			return ctx, nil, eerr
		}
		st, serr := s.startPersonSessionOn(ctx, tx, m.Person, m.Org, m.Member, basis, "")
		if serr != nil {
			return ctx, nil, serr
		}
		token = st.token
		up := entry.Entry{Kind: KindMemberSteppedUp, Target: memberRef(m.Member), Facts: map[string]any{"session": st.session, "previous_session": m.Session}}
		return asMember(ctx, m.Member, st.session), append([]entry.Entry{up}, st.entries...), nil
	})
	return token, err
}

// StartMemberPasskey starts the registration of another passkey of the caller's person.
func (s *Service) StartMemberPasskey(ctx context.Context, m Member) (Started, error) {
	if err := s.checkWayIn(ctx, m); err != nil {
		return Started{}, err
	}
	var out Started
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		if err := s.holdSession(ctx, tx, uuid.Nil, m.Session); err != nil {
			return err
		}
		handle, err := s.personHandle(ctx, tx, m.Person)
		if err != nil {
			return err
		}
		exclude, err := accessdb.New(tx).ListPersonKeyIDs(ctx, m.Person)
		if err != nil {
			return err
		}
		id, challenge, _, err := s.newPersonCeremony(ctx, tx, personCeremony{kind: personAddPasskey, session: m.Session, handle: handle})
		if err != nil {
			return err
		}
		o := s.creationOptions(challenge, handle, exclude)
		o.User.Name, o.User.DisplayName = "member", "Launchway member"
		out = Started{Ceremony: id, Create: &o}
		return nil
	})
	return out, err
}

// FinishMemberPasskey verifies the registration of a ceremony the caller's session started and stores the passkey.
func (s *Service) FinishMemberPasskey(ctx context.Context, m Member, ceremony uuid.UUID, reg RegistrationJSON) error {
	c, err := s.takePersonCeremony(ctx, personAddPasskey, "", m.Session, ceremony)
	if err != nil {
		return err
	}
	cred, err := s.verifyRegistration(c.challenge, reg)
	if err != nil {
		return err
	}
	return s.byMember(ctx, m, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		// The person is locked (holdSelf), which keeps two first passkeys, and a membership that arrives, from passing the check beside each
		// other.
		if merr := m.mayAddWayIn(ctx, tx); merr != nil {
			return ctx, nil, merr
		}
		added, aerr := addPersonPasskey(ctx, tx, m.Person, cred)
		if aerr != nil {
			return ctx, nil, aerr
		}
		added.Target = memberRef(m.Member)
		return ctx, []entry.Entry{added}, nil
	})
}

// RemoveMemberPasskey removes a passkey of the caller's person, never the last: removals of one person's passkeys run one after
// the other, so two at once cannot leave none.
func (s *Service) RemoveMemberPasskey(ctx context.Context, m Member, passkey uuid.UUID) error {
	if err := m.provedByPasskey(); err != nil {
		return err
	}
	return s.byMember(ctx, m, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		q := accessdb.New(tx)
		n, err := q.CountPersonKeys(ctx, m.Person)
		if err != nil {
			return ctx, nil, err
		}
		gone, err := q.DeletePersonKey(ctx, accessdb.DeletePersonKeyParams{ID: passkey, PersonID: m.Person})
		switch {
		case err != nil:
			return ctx, nil, err
		case gone != 1:
			return ctx, nil, ErrNotFound
		case n <= 1:
			return ctx, nil, ErrLastPasskey
		}
		return ctx, []entry.Entry{{Kind: KindMemberPasskeyGone, Target: memberRef(m.Member), Facts: map[string]any{"remaining": n - 1}}}, nil
	})
}

// MemberInfo is a member of an Organization as its members see it: no person and no passkey. The name is the one they go by here, empty
// for a member who has none yet.
type MemberInfo struct {
	Name     string
	ID       uuid.UUID
	Role     string
	State    string
	Origin   string
	JoinedAt time.Time
}

// ListMembers lists the members of the Organization the transaction is bound to, in id order after the id given, at most limit.
func (s *Service) ListMembers(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, after uuid.UUID, limit int32) ([]MemberInfo, error) {
	rows, err := memberdb.New(tx).ListMembers(ctx, memberdb.ListMembersParams{OrgID: scope.Organization().ID(), After: after, RowLimit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]MemberInfo, 0, len(rows))
	for _, r := range rows {
		name, oerr := s.openName(ctx, tx, scope, s.cols.memberName, r.ID, r.NameSealed)
		if oerr != nil {
			return nil, oerr
		}
		out = append(out, MemberInfo{Name: name, ID: r.ID, Role: r.Role, State: r.State, Origin: r.Origin, JoinedAt: r.JoinedAt})
	}
	return out, nil
}

// ChangeRole gives a member of the Organization the transaction is bound to another role, in that transaction, and records it in
// the Organization's ledger in the caller's name. Changes of roles in one Organization run one after the other, so the last Owner
// is never given another role (ErrLastOwner). Every server drops what it knew of the member's rights through the feed, and the
// member's API tokens end in the same transaction when the new role holds less than the old one. It says whether anything changed.
func (s *Service) ChangeRole(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, member uuid.UUID, role string) (bool, error) {
	if !slices.Contains(MemberRoles(), role) {
		return false, ErrRole
	}
	if s.rec == nil {
		return false, ErrConfig
	}
	org := scope.Organization().ID()
	q := memberdb.New(tx)
	owners, err := lockOwners(ctx, q, org)
	if err != nil {
		return false, err
	}
	row, err := q.GetMember(ctx, memberdb.GetMemberParams{OrgID: org, ID: member})
	if tenancy.IsNoRows(err) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if row.Role == role {
		return false, nil
	}
	if row.Role == RoleOwner && len(owners) <= 1 {
		return false, ErrLastOwner
	}
	if _, err = q.SetMemberRole(ctx, memberdb.SetMemberRoleParams{OrgID: org, ID: member, Role: role}); err != nil {
		return false, err
	}
	if err = ownersKeepWayIn(ctx, tx, org, owners, member, row.Role); err != nil {
		return false, err
	}
	if err = writeFeed(ctx, tx, accessdb.InsertPersonFeedRowParams{Kind: feedMember, OrganizationID: &org, MemberID: &member}); err != nil {
		return false, err
	}
	s.cache.dropMember(memberKey{org: org, member: member})
	if err = s.endBeyondRole(ctx, tx, scope, member, row.Role, role); err != nil {
		return false, err
	}
	return true, s.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindMemberRoleChanged, Target: memberRef(member), Facts: map[string]any{"from": row.Role, "to": role}})
}

// endBeyondRole ends what a member made under rights their new role does not hold: their API tokens, the invitations nobody has
// accepted and the join codes that are open. A token's use is its grant within the member's role as it is, so a promotion widens none and ends none.
func (s *Service) endBeyondRole(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, member uuid.UUID, from, to string) error {
	if s.roleWithin(from, to) {
		return nil
	}
	if _, err := s.withdrawInvitationsBy(ctx, tx, scope, member, invitationRoleChanged); err != nil {
		return err
	}
	if _, err := s.voidJoinCodesBy(ctx, tx, scope, member); err != nil {
		return err
	}
	if err := s.endDelegationsAndRecord(ctx, tx, scope, member); err != nil {
		return err
	}
	_, err := s.EndHolderTokens(ctx, tx, scope, TokenHolder{Kind: HolderMember, ID: member}, RevokedRoleChanged)
	return err
}

// ownersKeepWayIn refuses (ErrLastWayIn) that an Owner gives up the role when none of the others can sign in: one whose only way in
// is a provider that is off cannot be the last. An Owner who cannot sign in either may always change: that takes no way in away, and
// their tokens must be able to end. The role the member had, read under the lock, decides, and not the list: a member made an Owner
// while the change waited for the lock is not in it.
func ownersKeepWayIn(ctx context.Context, tx tenancy.Tx, org uuid.UUID, owners []uuid.UUID, leaving uuid.UUID, had string) error {
	if had != RoleOwner {
		return nil
	}
	err := haveWayIn(ctx, tx, org, slices.DeleteFunc(slices.Clone(owners), func(id uuid.UUID) bool { return id == leaving }))
	if errors.Is(err, ErrLastWayIn) && errors.Is(haveWayIn(ctx, tx, org, []uuid.UUID{leaving}), ErrLastWayIn) {
		return nil
	}
	return err
}

// Me is the caller's member: its id, name, role, Organization and when its session last proved a passkey.
func (s *Service) Me(ctx context.Context, m Member) (MemberInfo, error) {
	role, err := s.roleOf(ctx, m.Org, m.Member)
	if err != nil {
		return MemberInfo{}, err
	}
	var name string
	err = s.door.Org(ctx, m.Org, true, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		sealed, nerr := memberdb.New(tx).GetMemberName(ctx, memberdb.GetMemberNameParams{OrgID: m.Org, ID: m.Member})
		if tenancy.IsNoRows(nerr) {
			return nil
		}
		if nerr != nil {
			return nerr
		}
		name, nerr = s.openName(ctx, tx, scope, s.cols.memberName, m.Member, sealed)
		return nerr
	})
	if errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrGone) {
		err = errNotMember
	}
	return MemberInfo{Name: name, ID: m.Member, Role: role, State: "active"}, err
}

// Owners returns the member ids of the Organization's Owners, and nothing else about its members: what an operator needs to issue
// a recovery code for an Owner who lost every passkey, as no name exists to show. Showing them is recorded in the installation's
// trail, in the context's name, with the notice for the Organization's ledger in the same transaction.
func (s *Service) Owners(ctx context.Context, org uuid.UUID) ([]uuid.UUID, error) {
	owners, err := s.owners(ctx, org)
	if err != nil {
		return nil, err
	}
	n := int64(len(owners))
	err = s.byOperator(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		if nerr := s.Notify(ctx, tx, Notice{Org: org, Kind: KindOwnersListed, Target: entry.Ref{Kind: "organization", ID: org}, Facts: map[string]any{"owners": n}}); nerr != nil {
			return nil, nerr
		}
		shown := directory.Entry{Kind: KindOwnersShown, Facts: map[string]any{"organization": org.String(), "owners": n}}
		if a, ok := entry.ActorFrom(ctx); ok && a.Kind == entry.ActorOperator {
			shown.Operator = a.Ref
		}
		return []directory.Entry{shown}, nil
	})
	if err != nil {
		return nil, err
	}
	if derr := s.DeliverNotices(ctx); derr != nil {
		s.log.WarnContext(ctx, "access: the notices for the ledgers were not delivered now; the loop delivers them", "error", derr)
	}
	return owners, nil
}

// SoleOwner is the member id of the Organization's one Owner; ErrNotSoleOwner when it has more than one, or none.
func (s *Service) SoleOwner(ctx context.Context, org uuid.UUID) (uuid.UUID, error) {
	owners, err := s.owners(ctx, org)
	if err != nil {
		return uuid.Nil, err
	}
	if len(owners) != 1 {
		return uuid.Nil, ErrNotSoleOwner
	}
	return owners[0], nil
}

func (s *Service) owners(ctx context.Context, org uuid.UUID) ([]uuid.UUID, error) {
	var owners []uuid.UUID
	err := s.door.Org(ctx, org, true, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (err error) {
		owners, err = memberdb.New(tx).ListOwners(ctx, org)
		return err
	})
	return owners, err
}
