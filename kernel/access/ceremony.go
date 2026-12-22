package access

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// The kinds of ceremony.
const (
	ceremonySetup      = "setup"
	ceremonySignIn     = "sign_in"
	ceremonyStepUp     = "step_up"
	ceremonyAddPasskey = "add_passkey"
)

const (
	challengeBytes = 32
	handleBytes    = 32
	// minCredentialID is the shortest credential id stored (the table's check): an authenticator makes ids of at least 16
	// random bytes.
	minCredentialID = 16
)

// CredentialParam is one algorithm a registration offers.
type CredentialParam struct {
	Type string `json:"type"`
	Alg  int64  `json:"alg"`
}

// CredentialRef names a passkey in the options of a ceremony.
type CredentialRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// CreationOptions are the options of a registration, in the JSON form of WebAuthn (PublicKeyCredentialCreationOptionsJSON).
type CreationOptions struct {
	RP struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"rp"`
	User struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
	} `json:"user"`
	Challenge          string            `json:"challenge"`
	PubKeyCredParams   []CredentialParam `json:"pubKeyCredParams"`
	Timeout            int64             `json:"timeout"`
	ExcludeCredentials []CredentialRef   `json:"excludeCredentials"`
	Selection          struct {
		ResidentKey        string `json:"residentKey"`
		RequireResidentKey bool   `json:"requireResidentKey"`
		UserVerification   string `json:"userVerification"`
	} `json:"authenticatorSelection"`
	Attestation string `json:"attestation"`
}

// RequestOptions are the options of a sign-in, in the JSON form of WebAuthn (PublicKeyCredentialRequestOptionsJSON).
type RequestOptions struct {
	Challenge        string          `json:"challenge"`
	Timeout          int64           `json:"timeout"`
	RPID             string          `json:"rpId"`
	AllowCredentials []CredentialRef `json:"allowCredentials"`
	UserVerification string          `json:"userVerification"`
}

// RegistrationJSON is what the browser sends back from a registration.
type RegistrationJSON struct {
	ID       string `json:"id"`
	RawID    string `json:"rawId"`
	Type     string `json:"type"`
	Response struct {
		ClientDataJSON    string `json:"clientDataJSON"`
		AttestationObject string `json:"attestationObject"`
	} `json:"response"`
}

// AssertionJSON is what the browser sends back from a sign-in.
type AssertionJSON struct {
	ID       string `json:"id"`
	RawID    string `json:"rawId"`
	Type     string `json:"type"`
	Response struct {
		ClientDataJSON    string `json:"clientDataJSON"`
		AuthenticatorData string `json:"authenticatorData"`
		Signature         string `json:"signature"`
		UserHandle        string `json:"userHandle"`
	} `json:"response"`
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func unb64(s string) ([]byte, bool) {
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return b, err == nil
}

func (s *Service) creationOptions(challenge, handle []byte, exclude [][]byte) CreationOptions {
	var o CreationOptions
	o.RP.ID, o.RP.Name = s.rp.ID, "Launchway"
	o.User.ID, o.User.Name, o.User.DisplayName = b64(handle), "operator", "Installation operator"
	o.Challenge = b64(challenge)
	for _, alg := range webauthn.Algorithms() {
		o.PubKeyCredParams = append(o.PubKeyCredParams, CredentialParam{Type: "public-key", Alg: alg})
	}
	o.Timeout = CeremonyLife.Milliseconds()
	o.ExcludeCredentials = refs(exclude)
	o.Selection.ResidentKey, o.Selection.RequireResidentKey, o.Selection.UserVerification = "required", true, "required"
	o.Attestation = "none"
	return o
}

func (s *Service) requestOptions(challenge []byte, allow [][]byte) RequestOptions {
	return RequestOptions{Challenge: b64(challenge), Timeout: CeremonyLife.Milliseconds(), RPID: s.rp.ID, AllowCredentials: refs(allow), UserVerification: "required"}
}

func refs(ids [][]byte) []CredentialRef {
	out := []CredentialRef{}
	for _, id := range ids {
		out = append(out, CredentialRef{Type: "public-key", ID: b64(id)})
	}
	return out
}

// ceremonyRow is a ceremony that was taken: used once, by the browser or the session it is bound to.
type ceremonyRow struct {
	id, operator, hostCode uuid.UUID
	kind                   string
	challenge, handle      []byte
	spend                  spendFunc
}

// spendFunc marks a ceremony used, in the transaction of what it brings about, once what the browser sent has been verified:
// of any number that reach it, one passes and the others are refused.
type spendFunc func(ctx context.Context, tx tenancy.Tx) error

// spentAlready is the spend of a ceremony whose row was marked used when it was taken.
func spentAlready(context.Context, tenancy.Tx) error { return nil }

// spent is what an insert of a used row means: refused when one was there, or what it names is gone.
func spent(n int64, err error) error {
	switch {
	case tenancy.IsViolation(err):
		return errors.Join(errRefused, err)
	case err != nil:
		return err
	case n != 1:
		return errRefused
	}
	return nil
}

// rowOf is the id of the row a ceremony ends: the one in the cookie's token, or the one named when there is no cookie.
func rowOf(cookie string, named uuid.UUID) (uuid.UUID, bool) {
	if cookie == "" {
		return named, true
	}
	id, _, ok := parseToken(cookie)
	return id, ok
}

// takeCeremony finds the ceremony a browser's cookie (or a session) names, checks it is bound to that browser (or session), of
// the kind asked, and not expired. One that has a row is used here, in a transaction of its own: whatever happens after, it is
// never used again. One its cookie holds is used by the spend it returns, when what the browser sent has been verified, so that
// a finish that is refused writes nothing. Any failure is errRefused.
func (s *Service) takeCeremony(ctx context.Context, kind, cookie string, ceremony, session uuid.UUID) (ceremonyRow, error) {
	if isCarried(cookie) {
		return s.openCeremony(ctx, kind, cookie)
	}
	ceremony, ok := rowOf(cookie, ceremony)
	if !ok {
		return ceremonyRow{}, errRefused
	}
	var out ceremonyRow
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := accessdb.New(tx)
		row, err := q.GetCeremony(ctx, ceremony)
		if tenancy.IsNoRows(err) {
			return errRefused
		}
		if err != nil {
			return err
		}
		if err = s.boundTo(ctx, tx, row, cookie, session); err != nil {
			return err
		}
		now := s.clock.Now()
		if n, uerr := q.UseCeremony(ctx, accessdb.UseCeremonyParams{ID: row.ID, Now: now}); uerr != nil || n != 1 {
			return errors.Join(errRefused, uerr)
		}
		if row.Kind != kind || !now.Before(row.ExpiresAt) {
			return errUsed
		}
		out = ceremonyRow{id: row.ID, kind: row.Kind, challenge: row.Challenge, spend: spentAlready}
		if row.OperatorID != nil {
			out.operator = *row.OperatorID
		}
		if row.HostCodeID != nil {
			out.hostCode = *row.HostCodeID
		}
		if !row.HandleSealed.IsZero() {
			if out.handle, err = s.open(ctx, tx, s.cols.ceremonyHandle, row.ID, row.HandleSealed); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, errUsed) {
		// The ceremony is used (committed) and refused.
		return ceremonyRow{}, errRefused
	}
	return out, err
}

// openCeremony reads the ceremony a cookie holds and makes ready the row that will say it was used.
func (s *Service) openCeremony(ctx context.Context, kind, cookie string) (ceremonyRow, error) {
	var out ceremonyRow
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		id, c, err := s.uncarry(cookie, func(id uuid.UUID, sealed crypt.Sealed) ([]byte, error) {
			return s.open(ctx, tx, s.cols.ceremony, id, sealed)
		})
		if err != nil {
			return err
		}
		if c.Kind != kind {
			return errRefused
		}
		p := accessdb.SpendCeremonyParams{ID: id, Kind: c.Kind, Challenge: c.Challenge, ExpiresAt: time.UnixMilli(c.Expires)}
		if p.BindingSealed, err = s.seal(ctx, tx, s.cols.ceremony, id, verifier(purposeCeremony, []byte(cookie))); err != nil {
			return err
		}
		if c.Handle != nil {
			if p.HandleSealed, err = s.seal(ctx, tx, s.cols.ceremonyHandle, id, c.Handle); err != nil {
				return err
			}
		}
		if c.Operator != uuid.Nil {
			p.OperatorID = &c.Operator
		}
		if c.HostCode != uuid.Nil {
			p.HostCodeID = &c.HostCode
		}
		out = ceremonyRow{id: id, kind: c.Kind, challenge: c.Challenge, handle: c.Handle, operator: c.Operator, hostCode: c.HostCode,
			spend: func(ctx context.Context, tx tenancy.Tx) error {
				now := s.clock.Now()
				p.UsedAt = &now
				return spent(accessdb.New(tx).SpendCeremony(ctx, p))
			}}
		return nil
	})
	return out, err
}

// errUsed ends the transaction that took a ceremony of another kind or past its time: the use commits, the ceremony is refused.
var errUsed = errors.New("access: the ceremony is used and refused")

// boundTo checks the ceremony is bound to the browser that sends its cookie, or to the session given.
func (s *Service) boundTo(ctx context.Context, tx tenancy.Tx, row accessdb.GetCeremonyRow, cookie string, session uuid.UUID) error {
	if cookie == "" {
		if row.SessionID == nil || session == uuid.Nil || *row.SessionID != session {
			return errRefused
		}
		return nil
	}
	_, secret, _ := parseToken(cookie)
	if row.BindingSealed.IsZero() {
		return errRefused
	}
	plain, err := s.open(ctx, tx, s.cols.ceremony, row.ID, row.BindingSealed)
	if err != nil {
		return err
	}
	if !sameVerifier(verifier(purposeCeremony, secret), plain) {
		return errRefused
	}
	return nil
}

// newCeremony starts a ceremony in the caller's transaction and returns its id, its challenge and, for one bound to a browser,
// the value of its cookie.
func (s *Service) newCeremony(ctx context.Context, tx tenancy.Tx, kind string, session, operator, hostCode uuid.UUID, handle []byte) (uuid.UUID, []byte, string, error) {
	id, err := newRowID()
	if err != nil {
		return uuid.Nil, nil, "", err
	}
	challenge, err := newSecret(challengeBytes)
	if err != nil {
		return uuid.Nil, nil, "", err
	}
	if session == uuid.Nil {
		// Nobody is signed in: the cookie holds the ceremony and no row is written.
		cookie, cerr := s.carry(id, carried{Kind: kind, Challenge: challenge, Handle: handle, Operator: operator, HostCode: hostCode},
			func(plain []byte) (crypt.Sealed, error) { return s.seal(ctx, tx, s.cols.ceremony, id, plain) })
		return id, challenge, cookie, cerr
	}
	p := accessdb.InsertCeremonyParams{ID: id, Kind: kind, Challenge: challenge, ExpiresAt: s.clock.Now().Add(CeremonyLife), SessionID: &session}
	if handle != nil {
		if p.HandleSealed, err = s.seal(ctx, tx, s.cols.ceremonyHandle, id, handle); err != nil {
			return uuid.Nil, nil, "", err
		}
	}
	if operator != uuid.Nil {
		p.OperatorID = &operator
	}
	if hostCode != uuid.Nil {
		p.HostCodeID = &hostCode
	}
	return id, challenge, "", accessdb.New(tx).InsertCeremony(ctx, p)
}

// Started is a ceremony that started: its id (for one bound to a session), the browser's cookie (for one that is not) and the
// options for the browser.
type Started struct {
	Ceremony uuid.UUID
	Cookie   string
	Create   *CreationOptions
	Request  *RequestOptions
}

// StartSetup checks a host code and starts the registration of the passkey it is for: the first operator's, or a new one of
// the operator a recovery code names, for a request from address (Call.ClientAddress). A code that is wrong, voided, used,
// expired, or for the first operator once one exists is refused, the same way in every case; a try counts against its address,
// and a wrong one against the code.
func (s *Service) StartSetup(ctx context.Context, address, code string) (Started, error) {
	var out Started
	var refusedErr error
	of := ""
	if id, _, ok := parseTypedCode(code); ok {
		of = id.String()
	}
	if !s.codeTries.take(address, of, s.clock.Now()) {
		// The address has spent its tries: this one is not compared, and is counted, not recorded, as a refused step.
		s.refuse(ctx, "setup_start")
		return Started{}, errRefused
	}
	err := s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		r, entries, err := s.checkCode(ctx, tx, code)
		if isRefusal(err) && len(entries) > 0 {
			// A wrong try is counted and recorded; the transaction commits and the caller is refused.
			refusedErr = err
			return entries, nil
		}
		if err != nil {
			return nil, err
		}
		operator, handle := r.operator, []byte(nil)
		if r.purpose == purposeFirst {
			if operator, err = uuid.NewRandom(); err != nil {
				return nil, err
			}
			if handle, err = newSecret(handleBytes); err != nil {
				return nil, err
			}
		} else if handle, err = s.handleOf(ctx, tx, operator); err != nil {
			return nil, err
		}
		id, challenge, cookie, err := s.newCeremony(ctx, tx, ceremonySetup, uuid.Nil, operator, r.id, handle)
		if err != nil {
			return nil, err
		}
		exclude, err := accessdb.New(tx).ListKeyIDs(ctx, operator)
		if err != nil {
			return nil, err
		}
		o := s.creationOptions(challenge, handle, exclude)
		out = Started{Ceremony: id, Cookie: cookie, Create: &o}
		return []directory.Entry{{Kind: KindCodeAccepted, Facts: map[string]any{"code": r.id.String(), "purpose": r.purpose}}}, nil
	})
	if err == nil && refusedErr != nil {
		err = refusedErr
	}
	if isRefusal(err) {
		s.refuse(ctx, "setup_start")
	}
	return out, err
}

// handleOf opens the user handle of an operator.
func (s *Service) handleOf(ctx context.Context, tx tenancy.Tx, operator uuid.UUID) ([]byte, error) {
	op, err := accessdb.New(tx).GetOperator(ctx, operator)
	if tenancy.IsNoRows(err) {
		return nil, errRefused
	}
	if err != nil {
		return nil, err
	}
	return s.open(ctx, tx, s.cols.handle, op.ID, op.HandleSealed)
}

// FinishSetup verifies the registration of a setup ceremony the browser's cookie names, uses its code, and starts a session: of
// the first operator, made now with its first passkey, or of the operator a recovery code is for, whose other sessions end. It
// returns the session cookie's token. old is the token of a session the browser already holds, which ends (rotation).
func (s *Service) FinishSetup(ctx context.Context, cookie string, reg RegistrationJSON, old string) (string, error) {
	c, err := s.takeCeremony(ctx, ceremonySetup, cookie, uuid.Nil, uuid.Nil)
	if err == nil {
		var token string
		token, err = s.finishSetup(ctx, c, reg, old)
		if err == nil {
			return token, nil
		}
	}
	if isRefusal(err) {
		s.refuse(ctx, "setup_finish")
	}
	return "", err
}

func (s *Service) finishSetup(ctx context.Context, c ceremonyRow, reg RegistrationJSON, old string) (string, error) {
	cred, err := s.verifyRegistration(c.challenge, reg)
	if err != nil {
		return "", err
	}
	var token string
	err = s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		if serr := c.spend(ctx, tx); serr != nil {
			return nil, serr
		}
		q := accessdb.New(tx)
		now := s.clock.Now()
		if n, uerr := q.UseCode(ctx, accessdb.UseCodeParams{ID: c.hostCode, Now: now}); uerr != nil || n != 1 {
			return nil, errors.Join(errRefused, uerr)
		}
		var entries []directory.Entry
		_, operr := q.GetOperator(ctx, c.operator)
		first := tenancy.IsNoRows(operr)
		switch {
		case first:
			if n, cerr := q.CountOperators(ctx); cerr != nil || n != 0 {
				return nil, errors.Join(errRefused, cerr)
			}
			handle, herr := s.seal(ctx, tx, s.cols.handle, c.operator, c.handle)
			if herr != nil {
				return nil, herr
			}
			if ierr := q.InsertOperator(ctx, accessdb.InsertOperatorParams{ID: c.operator, Origin: purposeFirst, HandleSealed: handle}); ierr != nil {
				return nil, ierr
			}
			entries = append(entries, directory.Entry{Kind: KindCodeUsed, Facts: map[string]any{"code": c.hostCode.String(), "purpose": purposeFirst}},
				directory.Entry{Kind: KindOperatorCreated, Operator: c.operator, Facts: map[string]any{"origin": purposeFirst}})
		case operr != nil:
			return nil, operr
		default:
			recovered, rerr := s.recoverOperator(ctx, tx, c)
			if rerr != nil {
				return nil, rerr
			}
			entries = recovered
		}
		_, added, aerr := addPasskey(ctx, tx, c.operator, cred)
		if aerr != nil {
			return nil, aerr
		}
		started, terr := s.startSession(ctx, tx, c.operator, now, old)
		if terr != nil {
			return nil, terr
		}
		token = started.token
		return append(append(entries, added), started.entries...), nil
	})
	return token, err
}

// recoverOperator removes every passkey the operator a recovery code names had, then ends every session of the operator: one
// that was stolen rather than lost signs in no more. The order closes a race: a sign-in in flight holds its passkey's row, so the
// removal waits for it to commit, and the end of the sessions, a later statement, then sees and ends the session it started; a
// sign-in that begins later finds its passkey gone. The operator adds others once signed in again.
func (s *Service) recoverOperator(ctx context.Context, tx tenancy.Tx, c ceremonyRow) ([]directory.Entry, error) {
	q := accessdb.New(tx)
	if _, err := q.LockOperator(ctx, c.operator); err != nil {
		return nil, err
	}
	removed, err := q.DeleteOperatorKeys(ctx, c.operator)
	if err != nil {
		return nil, err
	}
	ended, err := s.endAll(ctx, tx, c.operator, uuid.Nil, endRecovery)
	if err != nil {
		return nil, err
	}
	entries := []directory.Entry{{Kind: KindCodeUsed, Operator: c.operator, Facts: map[string]any{"code": c.hostCode.String(), "purpose": purposeRecovery, "sessions_ended": ended}}}
	for _, id := range removed {
		entries = append(entries, directory.Entry{Kind: KindPasskeyRemoved, Operator: c.operator, Facts: map[string]any{"passkey": id.String(), "reason": endRecovery}})
	}
	return entries, nil
}

// verifyRegistration reads the browser's registration and verifies it against the challenge.
func (s *Service) verifyRegistration(challenge []byte, reg RegistrationJSON) (webauthn.Credential, error) {
	cd, ok1 := unb64(reg.Response.ClientDataJSON)
	att, ok2 := unb64(reg.Response.AttestationObject)
	raw, ok3 := unb64(reg.RawID)
	if !ok1 || !ok2 || !ok3 || reg.Type != "public-key" || reg.ID != reg.RawID {
		return webauthn.Credential{}, errRefused
	}
	cred, err := s.rp.VerifyRegistration(challenge, webauthn.Registration{ClientDataJSON: cd, AttestationObject: att})
	if err != nil || string(cred.ID) != string(raw) {
		return webauthn.Credential{}, errors.Join(errRefused, err)
	}
	return cred, nil
}

// addPasskey stores a verified credential as a passkey of the operator. A credential id that is registered already, or is being
// registered at the same moment, is ErrCredentialRegistered.
func addPasskey(ctx context.Context, tx tenancy.Tx, operator uuid.UUID, cred webauthn.Credential) (uuid.UUID, directory.Entry, error) {
	q := accessdb.New(tx)
	if _, err := q.GetKeyByID(ctx, cred.ID); err == nil {
		return uuid.Nil, directory.Entry{}, ErrCredentialRegistered
	} else if !tenancy.IsNoRows(err) {
		return uuid.Nil, directory.Entry{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, directory.Entry{}, err
	}
	aaguid, err := uuid.FromBytes(cred.AAGUID[:])
	if err != nil {
		return uuid.Nil, directory.Entry{}, err
	}
	alg, ok := algorithmOf(cred.Alg)
	if !ok || len(cred.ID) < minCredentialID {
		return uuid.Nil, directory.Entry{}, errRefused
	}
	err = q.InsertKey(ctx, accessdb.InsertKeyParams{
		ID: id, OperatorID: operator, Credential: cred.ID, PublicKey: cred.PublicKeyCOSE, Algorithm: alg, SignCount: int64(cred.SignCount),
		Aaguid: aaguid, IsBackupEligible: cred.BackupEligible, IsBackedUp: cred.BackedUp,
	})
	if tenancy.IsDuplicate(err) {
		// Registered by another transaction at the same moment.
		return uuid.Nil, directory.Entry{}, ErrCredentialRegistered
	}
	if err != nil {
		return uuid.Nil, directory.Entry{}, err
	}
	return id, directory.Entry{Kind: KindPasskeyAdded, Operator: operator, Facts: map[string]any{"passkey": id.String(), "algorithm": int64(alg), "backup_eligible": cred.BackupEligible}}, nil
}

// algorithmOf is the column's value of a pinned algorithm.
func algorithmOf(alg int64) (int32, bool) {
	switch alg {
	case webauthn.AlgES256:
		return -7, true
	case webauthn.AlgEdDSA:
		return -8, true
	case webauthn.AlgRS256:
		return -257, true
	}
	return 0, false
}

// StartSignIn starts a sign-in with a passkey the browser picks (a discoverable credential): no name is asked, so nothing tells
// whether an operator exists.
func (s *Service) StartSignIn(ctx context.Context) (Started, error) {
	var out Started
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		id, challenge, cookie, err := s.newCeremony(ctx, tx, ceremonySignIn, uuid.Nil, uuid.Nil, uuid.Nil, nil)
		if err != nil {
			return err
		}
		o := s.requestOptions(challenge, nil)
		out = Started{Ceremony: id, Cookie: cookie, Request: &o}
		return nil
	})
	return out, err
}

// FinishSignIn verifies the assertion of a sign-in the browser's cookie names and starts a session of the passkey's operator. A
// passkey that does not exist takes the same work as one whose signature is wrong, and both are refused the same way.
func (s *Service) FinishSignIn(ctx context.Context, cookie string, a AssertionJSON, old string) (string, error) {
	c, err := s.takeCeremony(ctx, ceremonySignIn, cookie, uuid.Nil, uuid.Nil)
	var token string
	if err == nil {
		err = s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
			operator, used, aerr := s.assert(ctx, tx, c.challenge, a, uuid.Nil)
			if aerr != nil {
				return nil, aerr
			}
			if aerr = c.spend(ctx, tx); aerr != nil {
				return nil, aerr
			}
			started, serr := s.startSession(ctx, tx, operator, s.clock.Now(), old)
			if serr != nil {
				return nil, serr
			}
			token = started.token
			return append([]directory.Entry{used}, started.entries...), nil
		})
	}
	if isRefusal(err) {
		s.refuse(ctx, "sign_in_finish")
	}
	return token, err
}

// decoded is an assertion as the browser sent it, decoded: ok is false when any part is not strict base64url or the credential
// is not a public key named the same way twice.
type decoded struct {
	raw, handle []byte
	assertion   webauthn.Assertion
	ok          bool
}

func decodeAssertion(a AssertionJSON) decoded {
	raw, ok1 := unb64(a.RawID)
	cd, ok2 := unb64(a.Response.ClientDataJSON)
	ad, ok3 := unb64(a.Response.AuthenticatorData)
	sig, ok4 := unb64(a.Response.Signature)
	handle, ok5 := unb64(a.Response.UserHandle)
	return decoded{
		raw: raw, handle: handle, assertion: webauthn.Assertion{ClientDataJSON: cd, AuthenticatorData: ad, Signature: sig},
		ok: ok1 && ok2 && ok3 && ok4 && ok5 && a.Type == "public-key" && a.ID == a.RawID,
	}
}

// assert verifies an assertion in the caller's transaction: the passkey it names (of the operator given, unless that is the nil
// id), the user handle, the signature and the counter, and records the use. It returns the operator and the entry of the use.
func (s *Service) assert(ctx context.Context, tx tenancy.Tx, challenge []byte, a AssertionJSON, of uuid.UUID) (uuid.UUID, directory.Entry, error) {
	in := decodeAssertion(a)
	q := accessdb.New(tx)
	pk, err := q.GetKeyByID(ctx, in.raw)
	known := err == nil
	if err != nil && !tenancy.IsNoRows(err) {
		return uuid.Nil, directory.Entry{}, err
	}
	count, countOK := uint32Of(pk.SignCount)
	stored := webauthn.Stored{PublicKeyCOSE: s.dummy}
	if known {
		stored = webauthn.Stored{PublicKeyCOSE: pk.PublicKey, SignCount: count, BackupEligible: pk.IsBackupEligible}
	}
	// The same work whether the passkey exists or not: an unknown one is verified against a key nobody holds.
	got, verr := s.rp.VerifyAssertion(challenge, in.assertion, stored)
	if !known || !countOK || verr != nil || !in.ok || (of != uuid.Nil && pk.OperatorID != of) {
		return uuid.Nil, directory.Entry{}, errors.Join(errRefused, verr)
	}
	handle, err := s.handleOf(ctx, tx, pk.OperatorID)
	if err != nil {
		return uuid.Nil, directory.Entry{}, err
	}
	if !sameHandle(handle, in.handle) {
		return uuid.Nil, directory.Entry{}, errRefused
	}
	if err = s.useKey(ctx, tx, pk, got); err != nil {
		return uuid.Nil, directory.Entry{}, err
	}
	return pk.OperatorID, directory.Entry{Kind: KindSignedIn, Operator: pk.OperatorID, Facts: map[string]any{"passkey": pk.ID.String()}}, nil
}

// useKey moves the counter of an operator's verified passkey on, if no other use moved it since it was read. The operator is locked before
// their passkey and their session, as whatever changes those takes them.
func (s *Service) useKey(ctx context.Context, tx tenancy.Tx, pk accessdb.GetKeyByIDRow, got webauthn.Asserted) error {
	q := accessdb.New(tx)
	if _, err := q.LockOperator(ctx, pk.OperatorID); tenancy.IsNoRows(err) {
		return errRefused
	} else if err != nil {
		return err
	}
	n, err := q.UseKey(ctx, accessdb.UseKeyParams{ID: pk.ID, ReadCount: pk.SignCount, SignCount: int64(got.SignCount), IsBackedUp: got.BackedUp, UsedAt: s.clock.Now()})
	if err == nil && n != 1 {
		err = errRefused
	}
	return err
}

func sameHandle(a, b []byte) bool { return len(a) == handleBytes && sameBytes(a, b) }

func uint32Of(n int64) (uint32, bool) {
	if n < 0 || n > 1<<32-1 {
		return 0, false
	}
	return uint32(n), true
}

// dummyKey is the COSE form of a P-256 key made for this server, which no passkey has.
func dummyKey() []byte {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil
	}
	point, err := k.PublicKey.Bytes()
	if err != nil || len(point) != 65 {
		return nil
	}
	out := []byte{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20}
	out = append(out, point[1:33]...)
	out = append(out, 0x22, 0x58, 0x20)
	return append(out, point[33:]...)
}

// StartStepUp starts a step-up of the caller's session: a passkey of the operator, asked again.
func (s *Service) StartStepUp(ctx context.Context, operator, session uuid.UUID) (Started, error) {
	var out Started
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		if err := s.holdOperator(ctx, tx); err != nil {
			return err
		}
		allow, err := accessdb.New(tx).ListKeyIDs(ctx, operator)
		if err != nil {
			return err
		}
		id, challenge, _, err := s.newCeremony(ctx, tx, ceremonyStepUp, session, operator, uuid.Nil, nil)
		if err != nil {
			return err
		}
		o := s.requestOptions(challenge, allow)
		out = Started{Ceremony: id, Request: &o}
		return nil
	})
	return out, err
}

// FinishStepUp verifies the assertion of a step-up started by the caller's session, ends that session and starts a new one
// whose passkey assertion is now (the session id rotates), and returns the new cookie's token.
func (s *Service) FinishStepUp(ctx context.Context, operator, session, ceremony uuid.UUID, a AssertionJSON) (string, error) {
	c, err := s.takeCeremony(ctx, ceremonyStepUp, "", ceremony, session)
	if err != nil {
		return "", err
	}
	var token string
	err = s.byOperator(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		_, used, aerr := s.assert(ctx, tx, c.challenge, a, operator)
		if aerr != nil {
			return nil, aerr
		}
		if eerr := s.endOne(ctx, tx, operator, session, endRotated); eerr != nil {
			return nil, eerr
		}
		started, serr := s.startSession(ctx, tx, operator, s.clock.Now(), "")
		if serr != nil {
			return nil, serr
		}
		token = started.token
		used.Kind, used.Facts["previous_session"] = KindSteppedUp, session.String()
		return append([]directory.Entry{used}, started.entries...), nil
	})
	return token, err
}

// StartAddPasskey starts the registration of another passkey for the caller.
func (s *Service) StartAddPasskey(ctx context.Context, operator, session uuid.UUID) (Started, error) {
	var out Started
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		if err := s.holdOperator(ctx, tx); err != nil {
			return err
		}
		handle, err := s.handleOf(ctx, tx, operator)
		if err != nil {
			return err
		}
		exclude, err := accessdb.New(tx).ListKeyIDs(ctx, operator)
		if err != nil {
			return err
		}
		id, challenge, _, err := s.newCeremony(ctx, tx, ceremonyAddPasskey, session, operator, uuid.Nil, handle)
		if err != nil {
			return err
		}
		o := s.creationOptions(challenge, handle, exclude)
		out = Started{Ceremony: id, Create: &o}
		return nil
	})
	return out, err
}

// FinishAddPasskey verifies the registration of a ceremony the caller's session started and stores the passkey.
func (s *Service) FinishAddPasskey(ctx context.Context, operator, session, ceremony uuid.UUID, reg RegistrationJSON) (uuid.UUID, error) {
	c, err := s.takeCeremony(ctx, ceremonyAddPasskey, "", ceremony, session)
	if err != nil {
		return uuid.Nil, err
	}
	cred, err := s.verifyRegistration(c.challenge, reg)
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err = s.byOperator(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		added, entry, aerr := addPasskey(ctx, tx, operator, cred)
		if aerr != nil {
			return nil, aerr
		}
		id = added
		return []directory.Entry{entry}, nil
	})
	return id, err
}

// ErrCredentialRegistered means the credential of a registration is a passkey already.
var ErrCredentialRegistered = errors.New("access: the credential is registered already")

// ErrLastPasskey means the operator's last passkey cannot be removed: there would be no way to sign in.
var ErrLastPasskey = errors.New("access: the last passkey cannot be removed")

// ErrNotFound means the operator has no such passkey or session.
var ErrNotFound = errors.New("access: not found")

// RemovePasskey removes a passkey of the caller, never the last.
func (s *Service) RemovePasskey(ctx context.Context, operator, passkey uuid.UUID) error {
	return s.byOperator(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		return removePasskey(ctx, tx, operator, passkey)
	})
}

// removePasskey removes the operator's passkey in the caller's transaction, unless it is the last.
func removePasskey(ctx context.Context, tx tenancy.Tx, operator, passkey uuid.UUID) ([]directory.Entry, error) {
	q := accessdb.New(tx)
	// Removals of one operator's passkeys run one after the other, so two at once cannot leave none.
	if _, err := q.LockOperator(ctx, operator); tenancy.IsNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	n, err := q.CountKeys(ctx, operator)
	if err != nil {
		return nil, err
	}
	gone, err := q.DeleteKey(ctx, accessdb.DeleteKeyParams{ID: passkey, OperatorID: operator})
	switch {
	case err != nil:
		return nil, err
	case gone != 1:
		return nil, ErrNotFound
	case n <= 1:
		return nil, ErrLastPasskey
	}
	return []directory.Entry{{Kind: KindPasskeyRemoved, Operator: operator, Facts: map[string]any{"passkey": passkey.String()}}}, nil
}

// sameBytes compares in constant time.
func sameBytes(a, b []byte) bool { return len(a) == len(b) && subtle.ConstantTimeCompare(a, b) == 1 }
