package access

// Role servers are the servers that do a role's work (a Git server, a device server) for the installation or for one Organization.
// This file holds what they are and the moves they may make: the states of a server and of a replica, the pure tables of the moves
// between them, the text of a join code, the bounds on what one owner or one server may hold, and the kinds of the entries every
// change writes. The changes themselves (roles_service.go) take their turns under the row lock and check every move here.
//
// A role server is registered, pending, by an operator (platform-run) or an Organization's Owner (customer-run). A join code names
// the server and, through it, the role. A replica joins with the code, the public key it made and a proof that it holds the private
// key, and starts pending: it is active only when a person confirms the fingerprint of its key. A server leaves pending for ready
// when its first active replica has reported its self-check; that move is not made here, and the table refuses it until it is.

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// The states of a role server: enrollment readiness only, never reachability.
const (
	RoleServerPending = "pending"
	RoleServerReady   = "ready"
	RoleServerRevoked = "revoked"
)

// The states of a replica.
const (
	RoleReplicaPending = "pending"
	RoleReplicaActive  = "active"
	RoleReplicaRevoked = "revoked"
)

// Who runs a server: the installation's operator, or the Organization that owns it.
const (
	RunByPlatform = "platform"
	RunByCustomer = "customer"
)

// The reasons a server or a replica was revoked.
const (
	RoleRevokedByPerson   = "revoked"
	RoleRevokedRejected   = "rejected"
	RoleRevokedWithServer = "server_revoked"
	RoleRevokedWithOrg    = "organization_deleted"
)

// RoleServerMoveAllowed says whether a server may move from one state to another. A server is revoked from either state; ready is
// reached only by the self-check of its first replica, which the control plane does not take yet, so pending to ready is not a move
// here; revoked is the end.
func RoleServerMoveAllowed(from, to string) bool {
	switch from {
	case RoleServerPending, RoleServerReady:
		return to == RoleServerRevoked
	}
	return false
}

// RoleReplicaMoveAllowed says whether a replica may move from one state to another: a pending replica is confirmed (active) or
// refused (revoked), an active one is revoked, and revoked is the end.
func RoleReplicaMoveAllowed(from, to string) bool {
	switch from {
	case RoleReplicaPending:
		return to == RoleReplicaActive || to == RoleReplicaRevoked
	case RoleReplicaActive:
		return to == RoleReplicaRevoked
	}
	return false
}

// The bounds that keep the records of roles from growing without limit. An owner (the installation for the platform's servers, an
// Organization for its own) has at most MaxRoleServers servers that are not revoked and at most MaxRoleServersHeld rows of servers (a revoked
// one stays as a record until a later erasure step removes it); a server has at most MaxRoleReplicas replicas that are not revoked (the sweep removes a revoked one
// after roleReplicaKept), at most MaxRoleCodes codes that can still join, and at most MaxRoleCodesHeld rows of codes that the sweep
// has not removed yet.
const (
	MaxRoleServers = 256
	// MaxRoleServersHeld is the most rows of servers an owner holds, revoked ones included, until the erasure of a deleted Organization
	// removes them: four times the servers that may be live, so an owner can replace its servers many times over and a loop of
	// registering and revoking is stopped.
	MaxRoleServersHeld = 1024
	MaxRoleReplicas    = 256
	MaxRoleCodes       = 64
	MaxRoleCodesHeld   = 1024
	// MaxRoleCodeUses is the most replicas one code may enroll, and MaxRoleCodeLife the longest a code lives; RoleCodeLife is how long
	// it lives when its issuer says nothing.
	MaxRoleCodeUses = MaxRoleReplicas
	MaxRoleCodeLife = 7 * 24 * time.Hour
	RoleCodeLife    = time.Hour
	// RoleKeyLife is how long a replica's key is good for when it joins: a key has a life and expires unless it is rotated.
	RoleKeyLife = 90 * 24 * time.Hour
	// MaxRolePage is the most rows a list returns.
	MaxRolePage = 100
	// roleSweepBatch is how many codes one run of the sweep removes, and roleCodeKept how long an expired code stays before it is.
	roleSweepBatch = 1000
	roleCodeKept   = 24 * time.Hour
	// RolePendingLife is how long a replica that joined may wait to be confirmed: after it, a confirmation is refused and the sweep removes the
	// replica.
	RolePendingLife = 24 * time.Hour
	// roleReplicaKept is how long a revoked replica's row stays before the sweep removes it.
	roleReplicaKept = 30 * 24 * time.Hour
	// roleServerBatch is how many servers of a deleted Organization one step of its erasure revokes.
	roleServerBatch = 50
)

// Errors of the role records.
var (
	// ErrRoleRequest: a role, a name, a number of uses, a life, a page or a limit outside what is allowed.
	ErrRoleRequest = errors.New("access: the request for a role server is not valid")
	// ErrRoleExists: the owner has a server of that role and name that is not revoked.
	ErrRoleExists = errors.New("access: a role server of that name exists")
	// ErrRoleLimit: the owner or the server holds as many records as it may.
	ErrRoleLimit = errors.New("access: the role server holds as many records as it may")
	// ErrRoleState: the move is not one the state table allows.
	ErrRoleState = errors.New("access: the role server or replica is not in a state that allows this")
	// ErrRoleEntriesOff: the installation has not been told that every instance reads an entry made in a replica's name, so a
	// replica's own acts, which are recorded so, wait.
	ErrRoleEntriesOff = errors.New("access: the installation does not record a replica's own acts yet")
	// ErrRoleActor: the caller is not of a kind that may do this.
	// ErrRoleFingerprint: the fingerprint given for a confirmation is not the one of the replica's key.
	ErrRoleFingerprint = errors.New("access: the fingerprint is not the one of the replica's key")
	ErrRoleActor       = errors.New("access: the caller may not do this to a role server")
	// errRoleNoChange: a change that finds nothing to change, such as a revocation of what is revoked; it succeeds, records nothing and
	// leaves the transaction rolled back.
	errRoleNoChange = errors.New("access: nothing to change")
)

// The kinds of the entries about role servers: in the ledger of the owning Organization for a customer-run server, and in the
// installation's trail for a platform-run one. None holds a code, a secret or a key.
const (
	KindRoleServerRegistered entry.Kind = "access.role_server.registered"
	KindRoleServerRevoked    entry.Kind = "access.role_server.revoked"
	KindRoleCodeIssued       entry.Kind = "access.role_code.issued"
	KindRoleCodeVoided       entry.Kind = "access.role_code.voided"
	KindRoleReplicaJoined    entry.Kind = "access.role_replica.joined"
	KindRoleReplicaConfirmed entry.Kind = "access.role_replica.confirmed"
	KindRoleReplicaRejected  entry.Kind = "access.role_replica.rejected"
	KindRoleReplicaRevoked   entry.Kind = "access.role_replica.revoked"
	// KindRolePendingRejected is one entry for the refusal of every pending replica of a server at once, with how many.
	KindRolePendingRejected entry.Kind = "access.role_replicas.pending_rejected"
)

// roleKinds are the kinds of the entries about role servers, as the installation's trail names them.
func roleKinds() []string {
	return []string{
		string(KindRoleServerRegistered), string(KindRoleServerRevoked), string(KindRoleCodeIssued), string(KindRoleCodeVoided),
		string(KindRoleReplicaJoined), string(KindRoleReplicaConfirmed), string(KindRoleReplicaRejected), string(KindRoleReplicaRevoked),
		string(KindRolePendingRejected), string(KindRoleKeyRotated), string(KindRoleOldKeyUsed),
	}
}

// roleSpecs are the kinds of the entries about role servers that an Organization's ledger declares.
func roleSpecs() []entry.Spec {
	id := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldUUID} }
	text := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldString, Max: 40} }
	count := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldInt} }
	return []entry.Spec{
		{Kind: KindRoleServerRegistered, Explain: "A role server was registered, pending, for the Organization.", Fields: []entry.Field{id("server"), text("role"), text("name"), text("run_by")}},
		{Kind: KindRoleServerRevoked, Explain: "A role server was revoked, and every replica of it with it.", Fields: []entry.Field{id("server"), count("replicas"), text("reason")}},
		{Kind: KindRoleCodeIssued, Explain: "A join code for a role server was issued: how many replicas may join with it, and until when.", Fields: []entry.Field{id("code"), id("server"), count("uses"), {Name: "expires_at", Type: entry.FieldTime}}},
		{Kind: KindRoleCodeVoided, Explain: "A join code for a role server was voided before it was used up.", Fields: []entry.Field{id("code"), id("server")}},
		{Kind: KindRoleReplicaJoined, Explain: "A replica joined a role server with a join code and registered its public key: it is pending until a person confirms its fingerprint.", Fields: []entry.Field{id("server"), id("replica"), count("key_version"), count("versions")}},
		{Kind: KindRoleReplicaConfirmed, Explain: "A person confirmed the fingerprint of a replica's key: the replica is active.", Fields: []entry.Field{id("server"), id("replica"), count("key_version"), text("fingerprint")}},
		{Kind: KindRoleReplicaRejected, Explain: "A person refused a pending replica: it is revoked and never active.", Fields: []entry.Field{id("server"), id("replica")}},
		{Kind: KindRoleReplicaRevoked, Explain: "A replica was revoked: it is refused from now on.", Fields: []entry.Field{id("server"), id("replica")}},
		{Kind: KindRoleKeyRotated, Explain: "A replica moved to a new key: the key it left is refused from now on.", Fields: []entry.Field{id("server"), id("replica"), count("key_version")}},
		{Kind: KindRoleOldKeyUsed, Explain: "A call was signed with the key a replica left: it was refused; recorded the first time after each rotation.", Fields: []entry.Field{id("server"), id("replica"), count("key_version")}},
		{Kind: KindRolePendingRejected, Explain: "Every pending replica of a role server was refused at once: how many.", Fields: []entry.Field{id("server"), count("replicas")}},
	}
}

// The text of a role's join code: its prefix, then the server's id, the code's id and a 32-byte secret in one base 62 number, then a
// checksum, as an API token's is, so a text that is no code is refused without a database read. The prefix is its own: a code of a
// role server is never read as a Station's.
const (
	PrefixRoleJoin   = "lwe_"
	purposeRoleJoin  = "role join"
	roleFingerprintN = 16
)

// roleJoinCodeText is the text of a code, shown once.
func roleJoinCodeText(server, id uuid.UUID, secret []byte) (string, bool) {
	return apiTokenText(PrefixRoleJoin, server, id, secret)
}

// parseRoleJoinCode reads the text of a code: false for anything that is not one.
func parseRoleJoinCode(text string) (parsedToken, bool) {
	return parseSecretBase62(text, PrefixRoleJoin)
}

// RoleKeyFingerprint is what a person compares to confirm a replica's key: the first 16 bytes of the SHA-256 of the public key, in
// groups of four hexadecimal digits. The role server shows the same at its join.
func RoleKeyFingerprint(publicKey []byte) string {
	sum := sha256.Sum256(publicKey)
	plain := hex.EncodeToString(sum[:roleFingerprintN])
	groups := make([]string, 0, len(plain)/4)
	for i := 0; i < len(plain); i += 4 {
		groups = append(groups, plain[i:i+4])
	}
	return strings.Join(groups, "-")
}

// roleVersion is a version a replica advertises: the name of the core protocol or of a role, and a major and a minor number.
var roleVersion = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39} [0-9]{1,4}\.[0-9]{1,4}$`)

// validRoleVersions says whether the versions a replica advertised are one to eight, each well formed and none twice.
func validRoleVersions(versions []string) bool {
	if len(versions) < 1 || len(versions) > 8 {
		return false
	}
	seen := make(map[string]bool, len(versions))
	for _, v := range versions {
		if !roleVersion.MatchString(v) || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

// sameFingerprint compares a fingerprint typed or pasted with a replica's, without regard to case or to the dashes between groups,
// in constant time.
func sameFingerprint(given, want string) bool {
	clean := func(f string) string { return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(f), "-", "")) }
	return subtle.ConstantTimeCompare([]byte(clean(given)), []byte(clean(want))) == 1
}
