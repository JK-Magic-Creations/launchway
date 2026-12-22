package access

import (
	"context"
	"crypto/rsa"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The kinds of the entries a person's SSH keys write in the Organization's ledger they were added or removed from. They name the member
// and the type of the key, and no fingerprint: a fingerprint is the same in every Organization the person is a member of, and would
// tie the member to the person's others.
const (
	KindMemberSSHKeyAdded entry.Kind = "access.member.ssh_key_added"
	KindMemberSSHKeyGone  entry.Kind = "access.member.ssh_key_removed"
)

// The bounds on a person's SSH keys.
const (
	// MinRSABits is the shortest RSA key accepted.
	MinRSABits = 3072
	// MaxSSHKeys is how many keys one person may hold.
	MaxSSHKeys = 100
	// SSHKeyName bounds the name of a key, in characters.
	SSHKeyName = 60
	// sshUsedEvery is how stale the time a key was last used may be.
	sshUsedEvery = time.Hour
)

// Errors of the SSH keys.
var (
	// ErrSSHKeyInvalid wraps the refusal of a key, with the reason a person is shown.
	ErrSSHKeyInvalid = errors.New("access: the SSH key is not accepted")
	// ErrSSHKeyRegistered: the key belongs to a person already (this one or another: the answer is the same).
	ErrSSHKeyRegistered = errors.New("access: the SSH key is registered already")
	// ErrSSHKeyLimit: the person holds as many keys as may be held.
	ErrSSHKeyLimit = errors.New("access: the person holds as many SSH keys as may be held")
	// ErrSSHKeyUnknown: no person holds the key.
	ErrSSHKeyUnknown = errors.New("access: no person holds the SSH key")
)

// SSHKeyError is the refusal of a key: it satisfies errors.Is(err, ErrSSHKeyInvalid), and its Reason is what a person is shown.
type SSHKeyError struct{ Reason string }

// Error describes the refusal.
func (e *SSHKeyError) Error() string { return ErrSSHKeyInvalid.Error() + ": " + e.Reason }

// Is makes an SSHKeyError an ErrSSHKeyInvalid.
func (*SSHKeyError) Is(target error) bool { return target == ErrSSHKeyInvalid }

func invalidKey(format string, a ...any) error {
	return &SSHKeyError{Reason: fmt.Sprintf(format, a...)}
}

// ParseSSHKey reads one public key in the OpenSSH format (the line of a .pub file) and refuses what the server will not accept, with
// the reason: a private key, several lines, key options, a certificate, DSA and other types, and an RSA key under MinRSABits.
func ParseSSHKey(text string) (ssh.PublicKey, string, error) {
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return nil, "", invalidKey("paste a public key (the line of a .pub file)")
	case len(text) > 4096:
		return nil, "", invalidKey("the key is longer than a public key is")
	case strings.Contains(text, "PRIVATE KEY"):
		return nil, "", invalidKey("that is a private key; never share it. Paste the public key (the .pub file) instead")
	case strings.ContainsAny(text, "\r\n"):
		return nil, "", invalidKey("add one key at a time")
	case strings.HasPrefix(text, "ssh-dss"):
		return nil, "", invalidKey("DSA keys (ssh-dss) are obsolete and weak; create an ed25519 key with ssh-keygen -t ed25519")
	}
	key, comment, options, _, err := ssh.ParseAuthorizedKey([]byte(text))
	if err != nil {
		return nil, "", invalidKey("this is not a public key in the OpenSSH format (ssh-ed25519 AAAA... name)")
	}
	if len(options) > 0 {
		return nil, "", invalidKey("key options such as command= or from= are not supported; leave them out")
	}
	if _, isCert := key.(*ssh.Certificate); isCert {
		return nil, "", invalidKey("that is a certificate; register the public key it was made for")
	}
	return key, comment, checkKeyType(key)
}

func checkKeyType(key ssh.PublicKey) error {
	switch key.Type() {
	case ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoSKED25519, ssh.KeyAlgoSKECDSA256:
		return nil
	case ssh.KeyAlgoRSA:
		if ck, ok := key.(ssh.CryptoPublicKey); ok {
			if pk, ok := ck.CryptoPublicKey().(*rsa.PublicKey); ok && pk.N.BitLen() < MinRSABits {
				return invalidKey("this RSA key has %d bits and at least %d are required; create an ed25519 key with ssh-keygen -t ed25519", pk.N.BitLen(), MinRSABits)
			}
		}
		return nil
	}
	return invalidKey("%s keys are not accepted; use ed25519, ECDSA or RSA of at least %d bits", key.Type(), MinRSABits)
}

// SSHKeyInfo is a person's SSH key as the person sees it: never the key itself.
type SSHKeyInfo struct {
	ID          uuid.UUID
	Name        string
	Type        string
	Fingerprint string
	CreatedAt   time.Time
	LastUsedAt  *time.Time
}

// MemberSSHKeys lists the SSH keys of the caller's person, oldest first.
func (s *Service) MemberSSHKeys(ctx context.Context, m Member) ([]SSHKeyInfo, error) {
	var out []SSHKeyInfo
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		rows, err := accessdb.New(tx).ListSSHKeys(ctx, m.Person)
		if err != nil {
			return err
		}
		out = make([]SSHKeyInfo, 0, len(rows))
		for _, r := range rows {
			out = append(out, SSHKeyInfo{ID: r.ID, Name: r.Name, Type: r.KeyType, Fingerprint: r.KeySha256, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt})
		}
		return nil
	})
	return out, err
}

// sshKeyName is the name of a key: the one given, or else its comment.
func sshKeyName(name, comment string) (string, error) {
	if name = strings.TrimSpace(name); name == "" {
		name = strings.TrimSpace(comment)
	}
	if n := len([]rune(name)); n == 0 || n > SSHKeyName {
		return "", invalidKey("give the key a name of 1 to %d characters, such as the computer it is on", SSHKeyName)
	}
	return name, nil
}

// AddMemberSSHKey registers a public key as the caller's person's, under a name (when the name is empty, the comment of the key),
// and records it in the ledger of the caller's Organization. The fingerprint is unique among all keys of the installation: a key that
// is registered, by anyone, is ErrSSHKeyRegistered. Additions by one person run one after the other, so the bound on their number
// holds.
func (s *Service) AddMemberSSHKey(ctx context.Context, m Member, name, text string) (SSHKeyInfo, error) {
	if err := m.provedByPasskey(); err != nil {
		return SSHKeyInfo{}, err
	}
	key, comment, err := ParseSSHKey(text)
	if err != nil {
		return SSHKeyInfo{}, err
	}
	if name, err = sshKeyName(name, comment); err != nil {
		return SSHKeyInfo{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return SSHKeyInfo{}, err
	}
	info := SSHKeyInfo{ID: id, Name: name, Type: key.Type(), Fingerprint: ssh.FingerprintSHA256(key)}
	err = s.inOrg(ctx, m.Org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		q := accessdb.New(tx)
		if _, lerr := q.LockPerson(ctx, m.Person); lerr != nil {
			return ctx, nil, lerr
		}
		// One fingerprint names one key in the whole installation, a deploy key's too: additions of it run one after the other.
		if lerr := q.LockSSHFingerprint(ctx, info.Fingerprint); lerr != nil {
			return ctx, nil, lerr
		}
		held, herr := q.DeployKeyHoldsFingerprint(ctx, info.Fingerprint)
		if herr != nil {
			return ctx, nil, herr
		}
		if held {
			return ctx, nil, ErrSSHKeyRegistered
		}
		n, cerr := q.CountSSHKeys(ctx, m.Person)
		if cerr != nil {
			return ctx, nil, cerr
		}
		if n >= MaxSSHKeys {
			return ctx, nil, ErrSSHKeyLimit
		}
		ierr := q.InsertSSHKey(ctx, accessdb.InsertSSHKeyParams{ID: id, PersonID: m.Person, Name: name, KeyType: info.Type,
			KeySha256: info.Fingerprint, PublicKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))})
		if tenancy.IsDuplicate(ierr) {
			return ctx, nil, ErrSSHKeyRegistered
		}
		if ierr != nil {
			return ctx, nil, ierr
		}
		return ctx, []entry.Entry{{Kind: KindMemberSSHKeyAdded, Target: memberRef(m.Member), Facts: map[string]any{"key": id, "key_type": info.Type, "fingerprint": info.Fingerprint}}}, nil
	})
	if err != nil {
		return SSHKeyInfo{}, err
	}
	info.CreatedAt = s.clock.Now().UTC()
	return info, nil
}

// RemoveMemberSSHKey removes a key of the caller's person. A key of another person is ErrNotFound.
func (s *Service) RemoveMemberSSHKey(ctx context.Context, m Member, key uuid.UUID) error {
	if err := m.provedByPasskey(); err != nil {
		return err
	}
	return s.inOrg(ctx, m.Org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		q := accessdb.New(tx)
		fingerprint, err := q.DeleteSSHKey(ctx, accessdb.DeleteSSHKeyParams{ID: key, PersonID: m.Person})
		if tenancy.IsNoRows(err) {
			return ctx, nil, ErrNotFound
		}
		if err != nil {
			return ctx, nil, err
		}
		left, err := q.CountSSHKeys(ctx, m.Person)
		if err != nil {
			return ctx, nil, err
		}
		return ctx, []entry.Entry{{Kind: KindMemberSSHKeyGone, Target: memberRef(m.Member), Facts: map[string]any{"key": key, "fingerprint": fingerprint, "remaining": left}}}, nil
	})
}

// SSHKeyOwner is who a key signs in as: what a connection over SSH keeps from its sign-in. A person's key names the Person; a deploy
// key sets Deploy and names the Organization it belongs to (Org), and no person.
type SSHKeyOwner struct {
	Key, Person uuid.UUID
	Org         uuid.UUID
	Deploy      bool
}

// SSHKeyOwnerOf finds who holds the key with a SHA256 fingerprint, a person or an Organization's deploy key, as a sign-in over SSH
// asks. An unknown key, and a deploy key that has ended, is ErrSSHKeyUnknown.
func (s *Service) SSHKeyOwnerOf(ctx context.Context, fingerprint string) (SSHKeyOwner, error) {
	var out SSHKeyOwner
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		row, err := accessdb.New(tx).GetSSHKeyByFingerprint(ctx, fingerprint)
		if tenancy.IsNoRows(err) {
			out, err = s.deployKeyOwnerOf(ctx, tx, fingerprint)
			return err
		}
		if err != nil {
			return err
		}
		out = SSHKeyOwner{Key: row.ID, Person: row.PersonID}
		return nil
	})
	return out, err
}

// UsedSSHKey notes that a key signed in, in the bookkeeping that is not recorded: at most once an hour for one key.
func (s *Service) UsedSSHKey(ctx context.Context, owner SSHKeyOwner) error {
	now := s.clock.Now()
	return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		if owner.Deploy {
			return s.useDeployKey(ctx, tx, owner.Key)
		}
		_, err := accessdb.New(tx).UseSSHKey(ctx, accessdb.UseSSHKeyParams{ID: owner.Key, UsedAt: now, Before: now.Add(-sshUsedEvery)})
		return err
	})
}

// SSHPrincipal is the caller a key stands for in an Organization: the member the key's person is there, as the member's session makes
// them, bound to the Organization, with the key as the credential the ledger names. A person who is no active member of the
// Organization stands for no one there: the zero Principal, which the transport's door treats as it does any anonymous caller. What
// the member may do is the Authorizer's, as for a member signed in with a passkey.
func (s *Service) SSHPrincipal(ctx context.Context, owner SSHKeyOwner, org uuid.UUID) (api.Principal, error) {
	if owner.Deploy {
		return s.deployKeyPrincipal(ctx, owner, org)
	}
	var member uuid.UUID
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		// The key is looked up again for every command: a connection that was signed in with a key that has been removed since (by its
		// person, or by a recovery) is refused from then on, as a token that was revoked is.
		holder, err := accessdb.New(tx).GetSSHKeyPerson(ctx, owner.Key)
		if tenancy.IsNoRows(err) || err == nil && holder != owner.Person {
			return ErrSSHKeyUnknown
		}
		if err != nil {
			return err
		}
		m, err := accessdb.New(tx).GetMembership(ctx, accessdb.GetMembershipParams{PersonID: owner.Person, OrganizationID: org})
		if tenancy.IsNoRows(err) {
			return errNotMember
		}
		member = m
		return err
	})
	if errors.Is(err, errNotMember) {
		return api.Principal{}, nil
	}
	if err != nil {
		return api.Principal{}, err
	}
	if _, err = s.roleOf(ctx, org, member); errors.Is(err, errNotMember) {
		return api.Principal{}, nil
	}
	if err != nil {
		return api.Principal{}, err
	}
	return api.Principal{ID: member, Kind: entry.ActorPerson, Via: entry.ViaSession, TokenRef: owner.Key, Organization: org.String()}, nil
}
