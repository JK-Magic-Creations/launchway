// Package access is the identity part for the installation's operators: the host's one-time codes, passkeys, sessions, step-up,
// and the Authenticator and Authorizer the API part asks. An operator is who runs the installation; it is in no Organization.
// Every value it keeps that would let someone in (the verifier of a session, a code or a ceremony; a user handle) is sealed
// under the directory's key, and every change it makes is recorded in the installation's trail in its own transaction, through
// the directory's door (kernel/tenancy/directory), the only way this part reaches its tables.
package access

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/idprovider"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// The lifetimes and bounds of the operator's credentials.
const (
	// SessionIdle and SessionLife: a session of an operator ends after an hour without a request, and twelve hours after it
	// started, whatever happens.
	SessionIdle = time.Hour
	SessionLife = 12 * time.Hour
	// CeremonyLife is how long a ceremony may take from its start.
	CeremonyLife = 5 * time.Minute
	// CodeLife is how long a host code lives. Wrong tries never void it (only a new code, its use or its expiry does). Each
	// address (an IPv6 address as its /64) has CodeTriesFree tries, then one each CodeAddressEvery, on each server; a try beyond
	// that is not compared. All addresses together are held to a cap that only bounds guessing: the cell compares at most
	// CodeTriesBurst tries, then one more for every CodeTryEvery since the code was issued. Over a code's life that is at most
	// 100 + 60 000 = 60 100 compared tries against 2^128 codes: a chance below 2 in 10^34 of guessing it.
	CodeLife         = 10 * time.Minute
	CodeTriesFree    = 5
	CodeAddressEvery = 10 * time.Second
	CodeTriesBurst   = 100
	CodeTryEvery     = 10 * time.Millisecond
	// seenEvery is how stale the time a session was last seen may be in the database: the idle time is judged on it.
	seenEvery = time.Minute
)

// The cookies the identity part sets: the operator's session and the browser's side of a ceremony.
const (
	SessionCookie  = "__Host-lw_operator"
	CeremonyCookie = "__Host-lw_ceremony"
	// PersonCeremonyCookie binds a person's ceremony to the browser, apart from an operator's: starting one never cancels the other.
	PersonCeremonyCookie = "__Host-lw_person_ceremony"
)

// CSRFHeader is the header a request that changes something must carry, with its Origin the installation's: a page of another
// site cannot send it without the browser asking this server first, which it never allows.
const CSRFHeader = contract.CSRFHeader

// Errors of the identity part.
var (
	// ErrOperatorExists: a first-operator code is refused once any operator exists; the recovery command is the way back.
	ErrOperatorExists = errors.New("access: an operator exists; use the recovery command")
	// ErrNoOperator: a recovery code names an operator that does not exist.
	ErrNoOperator = errors.New("access: there is no such operator")
	// ErrReason: a recovery code needs a reason of 1 to 200 characters.
	ErrReason = errors.New("access: a recovery code needs a reason")
	// ErrConfig: a service cannot be made from the configuration.
	ErrConfig = errors.New("access: the service cannot be made")
	// errRefused: a ceremony failed; it is answered as unauthenticated, whatever the reason.
	errRefused = errors.New("access: refused")
)

// Config is what a Service is made from.
type Config struct {
	// Repositories tells what the Git part holds for an Organization, so that a deploy key names live repositories only. Without it no
	// deploy key can be added.
	Repositories RepositoryDirectory
	// Door is the directory's door of the cell.
	Door *directory.Door
	// Keys seals the identity part's values under the directory's key; the directory's key store must be configured on it.
	Keys *crypt.Service
	// Origin is the installation's public origin, such as https://launchway.example.com: the relying party of every passkey (its
	// host is the RP ID) and the only Origin a request that changes something may come from.
	Origin string
	// Cell is the name of the cell, for the installation's state.
	Cell string
	// Clock tells the time; Pacer paces the reading of the feed (once a second). Tests give fakes.
	Clock clock.Clock
	Pacer wait.Pacer
	// Logger receives the part's errors; it never receives a secret.
	Logger *slog.Logger
	// Polled, when set, is told the outcome of every read of the feed (nil for a good one): for the metrics of the wiring and for
	// tests that move time by hand.
	Polled func(err error)
	// Kept, when set, is told at the end of every second's housekeeping, which runs apart from the reads of the feed: for tests
	// that move time by hand.
	Kept func()
	// Backlog, when set, is told once a minute the state of the notices for the ledgers not yet delivered (see Notices): for the
	// metrics of the wiring, such as the age of the oldest and the number parked.
	Backlog func(NoticeBacklog)
	// FallbackWait is how long a request waits for a place to read the database while the feed is stale (default 100 ms).
	FallbackWait time.Duration
	// ReadPlaces is how many reads of one kind of credential (sessions, tokens, Stations) run at once, at least 2; the server
	// sets it so that the three together stay below the database pool. The default is 16.
	ReadPlaces int
	// MemoryOff has every question answered from the database, as a server does whose feed is stale: a test's way to see that nothing
	// depends on what the memory happens to hold. The server never sets it.
	MemoryOff bool
	// Recorder writes the entries about members in an Organization's ledger; Organizations finds an Organization by its slug, for
	// a member's sign-in. Without them nobody can be a member, and an Organization's routes refuse everyone.
	Recorder      Recorder
	Organizations Organizations
	// OrganizationByID finds an Organization by its id: for its state, since a role server of a suspended Organization enrolls no
	// replica, and for its slug, which a member's who-am-I names. Without it no replica joins a server of an Organization and no
	// member is told who they are.
	OrganizationByID func(ctx context.Context, id uuid.UUID) (tenancy.Organization, error)
	// Migrated says whether the kernel's migration of the name has been applied (admin.Cell.Migrated). Without it no identity provider is
	// turned on: see TurnOnIdentityConnection.
	Migrated func(ctx context.Context, name string) (bool, error)
	// Permissions is the contract's catalogue: the roles that hold each permission.
	Permissions []contract.Permission
	// Stations are the settings of the Stations' identity; Queue, when set, is the queue of station items: its items a revoked
	// Station held are made claimable in the revocation's transaction, and the operations of the Stations that claim and finish
	// them work on it. Waiters, when set, is where a claim that finds nothing waits (stations.Waiters); without it a claim does not
	// wait.
	Stations StationLimits
	// RoleEntries says that every instance of the installation is on a build that reads an entry whose actor is a replica of a role
	// server (the trail answers an older build with an error for it). Until it is set a replica's rotation is refused and nothing is
	// recorded in a replica's name. The flag goes away when the installation records the build of each live instance.
	RoleEntries bool
	Queue       *stations.Queue
	// Objects, when set, are the objects the Stations write for the items they hold (stations.Objects); without them those operations
	// answer that the server is not configured for them.
	Objects *stations.Objects
	Waiters *stations.Waiters
	// Jobs, when set, starts the Organization's schedule of the sweep of the claims a server remembers (SweepKind) when its first
	// Station joins, and of the sweep of the trips to its identity providers (SweepTripsKind) with its first connection: the job queue
	// implements it (jobs.Queue). Without it the claims of a Station are removed by its next claim only.
	Jobs SweepSubscriber
	// NoticeKinds are the kinds of the entries queued for an Organization's ledger that this part delivers (Notify): its own,
	// which it adds itself, and those of the operators' part on Organizations.
	NoticeKinds []entry.Spec
	// PrivateProviders are the hosts inside the installation's network on which its operator allows an OpenID Connect provider, each with
	// its port, the addresses it may have and, when not all may, the Organizations that may use it. Without it every provider is on a
	// public address.
	PrivateProviders []PrivateProvider
	// ProviderOptions are more options of the HTTP clients that reach the providers: a test's certificate authority.
	ProviderOptions []httpclient.Option
}

// PrivateProvider is a host inside the installation's network that an OpenID Connect provider may be on.
type PrivateProvider = idprovider.Host

// Recorder writes an entry in an Organization's ledger, in its transaction (the records part).
type Recorder interface {
	Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error
}

// Organizations finds an Organization by its slug.
type Organizations interface {
	Organization(ctx context.Context, slug string) (tenancy.Organization, error)
}

// Service is the identity part of one server.
type Service struct {
	repos    RepositoryDirectory
	door     *directory.Door
	keys     *crypt.Service
	rp       webauthn.RelyingParty
	cell     string
	clock    clock.Clock
	pacer    wait.Pacer
	log      *slog.Logger
	cols     columns
	cache    *cache
	fallback *fallback
	// tokenFallback caps the reads of API tokens from the database, apart from the sessions': a spray of well-formed random tokens fills
	// these places and no more.
	tokenFallback *fallback
	// stationFallback caps the reads of Stations and replicas, which are made on every request of theirs.
	stationFallback *fallback
	refused         refusals
	// uses is what this server has noted of the use of API tokens and not yet written.
	uses    *tokenUses
	polled  func(error)
	kept    func()
	backlog func(NoticeBacklog)
	// dummy is a key no credential has, verified against when a sign-in names a credential that does not exist, so the answer
	// takes the same work whether it exists or not.
	dummy []byte
	// dummyVerifier is a session verifier no session has, sealed and compared when a request names a session that does not
	// exist, so it costs what one that exists costs.
	dummyVerifier []byte
	// codeTries slows the tries of host and recovery codes, and inviteTries the tries of invitations (see addressTries).
	codeTries   *addressTries
	inviteTries *addressTries
	rec         Recorder
	orgs        Organizations
	orgByID     func(ctx context.Context, id uuid.UUID) (tenancy.Organization, error)
	migrated    func(ctx context.Context, name string) (bool, error)
	// holds says, for each role, the permissions it holds in an Organization.
	holds map[string]map[string]bool
	// noticeKinds are the kinds of the notices this part delivers.
	noticeKinds []entry.Spec
	// stationLimits are the settings of the Stations, joinTries slows the joins of Stations address by address, replays remembers
	// the ids of the Stations' assertions this server accepted, and queue is the queue of station items.
	stationLimits StationLimits
	// roleEntries is Config.RoleEntries.
	roleEntries   bool
	joinTries     *addressTries
	roleJoinTries *addressTries
	replays       *replays
	// roleReplays is the memory of the replicas' assertions, apart from the Stations'.
	roleReplays *replays
	// roleSeen remembers when this server stored the time each replica was seen, and roleOldKey when it counted a use of the key a
	// replica left.
	roleSeen, roleOldKey roleSeen
	queue                *stations.Queue
	objects              *stations.Objects
	waiters              *stations.Waiters
	jobs                 SweepSubscriber
	// providers talks to the OpenID Connect providers of the Organizations.
	providers *idprovider.Client
	// beforeAdmission is a test's: told, with the stage, after an assertion was verified ("verified") and again just before its
	// record is made in the database ("recording"): the gaps in which time passes.
	beforeAdmission func(stage string)
	// tokenCrypt is a test's: told "seal" or "open" at each use of an Organization's key for an API token's verifier; an error it
	// returns is the use's.
	tokenCrypt func(use string) error
	// grantAnyRole, set only by a test, makes MintToken skip the check of the grant against the holder's role, to make the token that
	// the Authorizer's own clamp is tested with.
	grantAnyRole bool
}

// columns are the sealed columns of the identity part.
type columns struct {
	session, code, ceremony, handle, ceremonyHandle                                                           crypt.Column
	personSession, personCode, personCeremony, personHandle, personCeremonyHandle, invitation, personCodeNote crypt.Column
	joinCode, apiToken, roleCode, tokenUse                                                                    crypt.Column
	clientSecret, subject, tripBinding, tripExchange, memberInvitation, memberInvitationName, memberName      crypt.Column
	// subjectIndex is the blind index of the accounts at providers.
	subjectIndex crypt.Column
}

// RepositoryState is what a repository is to an Organization.
type RepositoryState int

// The states of a repository: not there (never made, purged, or another Organization's), live, or in the trash.
const (
	RepositoryGone RepositoryState = iota
	RepositoryLive
	RepositoryTrashed
)

// RepositoryDirectory says what the Git part holds for an Organization, in the transaction of the call: the identity part names no
// table of a module, so the server gives it this.
type RepositoryDirectory interface {
	// States returns the state of each id that is a repository of the Organization, live or trashed; the others are not in the map.
	States(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]RepositoryState, error)
}

// newColumns names every sealed and blind column of the identity part.
func newColumns() (columns, error) {
	var cols columns
	var err error
	for _, c := range []struct {
		to            *crypt.Column
		table, column string
	}{
		{&cols.session, "kernel.sessions", "verifier_sealed"}, {&cols.code, "kernel.host_codes", "verifier_sealed"},
		{&cols.ceremony, "kernel.ceremonies", "binding_sealed"}, {&cols.handle, "kernel.operators", "handle_sealed"},
		{&cols.ceremonyHandle, "kernel.ceremonies", "handle_sealed"},
		{&cols.personSession, "kernel.person_sessions", "verifier_sealed"}, {&cols.personCode, "kernel.person_codes", "verifier_sealed"}, {&cols.personCodeNote, "kernel.person_codes", "note_sealed"},
		{&cols.personCeremony, "kernel.person_ceremonies", "binding_sealed"}, {&cols.personHandle, "kernel.people", "handle_sealed"},
		{&cols.personCeremonyHandle, "kernel.person_ceremonies", "handle_sealed"}, {&cols.invitation, "kernel.invitations", "verifier_sealed"},
		{&cols.joinCode, "kernel.station_join_codes", "verifier_sealed"}, {&cols.apiToken, "kernel.tokens", "verifier_sealed"}, {&cols.tokenUse, "kernel.token_use", "last_addr_sealed"},
		{&cols.roleCode, "kernel.role_join_codes", "verifier_sealed"},
		{&cols.clientSecret, "kernel.identity_connections", "client_secret_sealed"}, {&cols.subject, "kernel.external_identities", "subject_sealed"},
		{&cols.tripBinding, "kernel.identity_ceremonies", "binding_sealed"}, {&cols.tripExchange, "kernel.identity_ceremonies", "exchange_sealed"},
		{&cols.memberInvitation, "kernel.member_invitations", "verifier_sealed"}, {&cols.memberInvitationName, "kernel.member_invitations", "name_sealed"}, {&cols.memberName, "kernel.member_names", "name_sealed"},
	} {
		if *c.to, err = crypt.SealedColumn(c.table, c.column); err != nil {
			return columns{}, err
		}
	}
	if cols.subjectIndex, err = crypt.BlindColumn("kernel.external_identities", "subject_bidx"); err != nil {
		return columns{}, err
	}
	return cols, nil
}

// New makes the identity part.
func New(cfg Config) (*Service, error) {
	if cfg.Door == nil || cfg.Keys == nil || cfg.Clock == nil || cfg.Pacer == nil || cfg.Logger == nil {
		return nil, ErrConfig
	}
	rp, err := webauthn.NewRelyingParty(cfg.Origin)
	if err != nil {
		return nil, errors.Join(ErrConfig, err)
	}
	cols, err := newColumns()
	if err != nil {
		return nil, errors.Join(ErrConfig, err)
	}
	providers, err := idprovider.New(idprovider.Config{Clock: cfg.Clock, Log: cfg.Logger, Private: cfg.PrivateProviders, Options: cfg.ProviderOptions})
	if err != nil {
		return nil, errors.Join(ErrConfig, err)
	}
	places := cfg.ReadPlaces
	if places <= 0 {
		places = fallbackPlaces
	}
	waitFor := cfg.FallbackWait
	if waitFor <= 0 {
		waitFor = 100 * time.Millisecond
	}
	s := &Service{
		door: cfg.Door, keys: cfg.Keys, rp: rp, cell: cfg.Cell, clock: cfg.Clock, pacer: cfg.Pacer, log: cfg.Logger, cols: cols,
		polled: cfg.Polled, kept: cfg.Kept, backlog: cfg.Backlog, cache: newCache(cfg.Clock), fallback: newFallback(places, waitFor), tokenFallback: newFallback(places, waitFor), stationFallback: newFallback(places, waitFor), dummy: dummyKey(), codeTries: newAddressTries(),
		dummyVerifier: verifier(purposeSession, make([]byte, secretBytes)), inviteTries: newAddressTries(), rec: cfg.Recorder, orgs: cfg.Organizations, orgByID: cfg.OrganizationByID, migrated: cfg.Migrated,
		uses: newTokenUses(), holds: map[string]map[string]bool{}, noticeKinds: append(noticeSpecs(), cfg.NoticeKinds...),
	}
	s.cache.off = cfg.MemoryOff
	s.stationLimits = cfg.Stations.withDefaults()
	s.roleEntries = cfg.RoleEntries
	s.joinTries, s.roleJoinTries, s.queue, s.waiters = newAddressTries(), newAddressTries(), cfg.Queue, cfg.Waiters
	s.replays, s.roleReplays = newReplays(s.stationLimits.ReplayMemory, s.stationLimits.ReplayShare), newReplays(s.stationLimits.ReplayMemory, s.stationLimits.ReplayShare)
	s.jobs, s.objects, s.providers = cfg.Jobs, cfg.Objects, providers
	s.repos = cfg.Repositories
	for _, p := range cfg.Permissions {
		if p.Held != contract.HeldInOrganization {
			continue
		}
		for _, r := range p.Roles {
			if s.holds[r] == nil {
				s.holds[r] = map[string]bool{}
			}
			s.holds[r][p.Name] = true
		}
	}
	s.refused.start = cfg.Clock.Now()
	return s, nil
}

// Provision makes the directory's key if it has none, recorded in the installation's trail. The host's command that issues the
// first code calls it; it is safe to call again.
func (s *Service) Provision(ctx context.Context) error {
	read, write := s.keyDoors(string(crypt.PurposeData))
	return s.keys.ProvisionDirectory(ctx, read, write)
}

// PeerSecrets gives the secrets the servers of a cell derive for label from the installation's peer key, newest first, making the
// key first if there is none (crypt.Service.DirectoryDerived). Every server of the cell gets the same ones.
func (s *Service) PeerSecrets(ctx context.Context, label string) ([]crypt.Derived, error) {
	read, write := s.keyDoors(string(crypt.PurposePeer))
	if err := s.keys.ProvisionPeerKey(ctx, read, write); err != nil {
		return nil, err
	}
	var out []crypt.Derived
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) (err error) {
		out, err = s.keys.DirectoryDerived(ctx, tx, label)
		return err
	})
	return out, err
}

// RotatePeerKey makes a new version of the installation's peer key and returns it (crypt.Service.RotatePeerKey).
func (s *Service) RotatePeerKey(ctx context.Context, restarted bool) (uint32, error) {
	read, write := s.keyDoors(string(crypt.PurposePeer))
	return s.keys.RotatePeerKey(ctx, read, write, restarted)
}

// RewrapDirectory wraps the keys of the directory, the peer keys among them, under the key-encryption key ref, which the server is
// now given, and returns how many it changed (crypt.Service.RewrapDirectory). It records the whole run in the installation's
// trail, once: ref, its own count and organizations, the count of the keys of Organizations that the caller moved before.
func (s *Service) RewrapDirectory(ctx context.Context, ref string, organizations int) (int, error) {
	read, _ := s.keyDoors(string(crypt.PurposeData))
	record := func(ctx context.Context, installation int, fn func(ctx context.Context, tx tenancy.Tx) error) error {
		return s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
			facts := map[string]any{"key_ref": ref, "installation_keys": int64(installation), "organization_keys": int64(organizations)}
			return []directory.Entry{{Kind: KindKeysRewrapped, Facts: facts}}, fn(ctx, tx)
		})
	}
	n, err := s.keys.RewrapDirectory(ctx, read, record)
	if err != nil {
		// Nothing of the directory moved; the keys of Organizations that did are recorded all the same.
		return 0, errors.Join(err, record(ctx, 0, func(context.Context, tenancy.Tx) error { return nil }))
	}
	return n, nil
}

// RewrapStarted records that a run to move keys under ref begins, so that one that is killed is in the trail too.
func (s *Service) RewrapStarted(ctx context.Context, ref string) error {
	return s.door.Write(ctx, func(context.Context, tenancy.Tx) ([]directory.Entry, error) {
		return []directory.Entry{{Kind: KindRewrapStarted, Facts: map[string]any{"key_ref": ref}}}, nil
	})
}

// DirectoryKeysLeft is how many keys of the directory are not under ref (crypt.Service.DirectoryLeft).
func (s *Service) DirectoryKeysLeft(ctx context.Context, ref string) (int, error) {
	read, _ := s.keyDoors(string(crypt.PurposeData))
	return s.keys.DirectoryLeft(ctx, read, crypt.KeyRef(ref))
}

// keyDoors are the transactions a key of the directory is read and made in: the making is in the installation's trail.
func (s *Service) keyDoors(purpose string) (read, write crypt.GlobalDoor) {
	read = func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error {
		return s.door.Read(ctx, fn)
	}
	write = func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error {
		return s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
			return []directory.Entry{{Kind: KindKeyMade, Facts: map[string]any{"purpose": purpose}}}, fn(ctx, tx)
		})
	}
	return read, write
}

// seal and open seal a verifier or a handle under the directory's key for one column of one row.
func (s *Service) seal(ctx context.Context, tx tenancy.Tx, col crypt.Column, row uuid.UUID, plain []byte) (crypt.Sealed, error) {
	return s.keys.SealDirectory(ctx, tx, col, row, plain)
}

func (s *Service) open(ctx context.Context, tx tenancy.Tx, col crypt.Column, row uuid.UUID, sealed crypt.Sealed) ([]byte, error) {
	return s.keys.OpenDirectory(ctx, tx, col, row, sealed)
}
