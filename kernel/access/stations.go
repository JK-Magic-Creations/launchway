package access

// Stations are principals of an Organization, as its members are: the program on the customer's side that connects outbound only.
// A member makes a pool and issues a one-time join code for it; a Station makes its own Ed25519 key pair and exchanges the code, its
// public key and a proof that it holds the private key for an identity in the pool (Join). Every later request carries an assertion
// the Station signs with that key for the one operation it calls (kernel/access/stationkey), valid for at most
// StationLimits.AssertionLife and accepted once by a server; the server keeps only the public key and the join code's sealed
// verifier, so nothing it stores lets a Station in. A Station is read on every request it signs, so a revoked Station, or a token
// signed under a key it rotated away from, is refused on every server from the commit on.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/actor"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/stationdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationrule"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// StationLimits are the settings of the Stations' identity. A zero field takes its default.
type StationLimits struct {
	// JoinCodeLife is how long a join code lives when its issuer says nothing (default 1 hour), MaxJoinCodeLife the longest it may
	// (default 7 days) and MaxJoinUses the most Stations one code may join (default 1,000).
	JoinCodeLife, MaxJoinCodeLife time.Duration
	MaxJoinUses                   int
	// AssertionLife is the longest a Station's assertion may be valid for (default 60 seconds) and MaxSkew how far the Station's
	// clock may be from the server's (default 2 minutes).
	AssertionLife, MaxSkew time.Duration
	// ReplayMemory is how many assertion ids a server remembers to refuse a second use (default 1,048,576). A server whose memory is
	// full of ids that have not yet expired refuses new assertions until one expires: it never forgets one early.
	ReplayMemory int
	// ReplayShare is how many of those one Station or one replica may hold (default 65,536): one that reaches it is refused alone.
	ReplayShare int
	// MaxLabels is the most labels a join code gives (default 32).
	MaxLabels int
}

// DefaultStationLimits are the settings a zero StationLimits takes.
func DefaultStationLimits() StationLimits {
	return StationLimits{
		JoinCodeLife: time.Hour, MaxJoinCodeLife: 7 * 24 * time.Hour, MaxJoinUses: 1000,
		AssertionLife: 60 * time.Second, MaxSkew: 2 * time.Minute, ReplayMemory: 1 << 20, ReplayShare: 1 << 16, MaxLabels: 32,
	}
}

func (l StationLimits) withDefaults() StationLimits {
	d := DefaultStationLimits()
	for _, f := range []struct{ v, def *time.Duration }{{&l.JoinCodeLife, &d.JoinCodeLife}, {&l.MaxJoinCodeLife, &d.MaxJoinCodeLife}, {&l.AssertionLife, &d.AssertionLife}, {&l.MaxSkew, &d.MaxSkew}} {
		if *f.v <= 0 {
			*f.v = *f.def
		}
	}
	if l.MaxJoinUses <= 0 {
		l.MaxJoinUses = d.MaxJoinUses
	}
	if l.ReplayMemory <= 0 {
		l.ReplayMemory = d.ReplayMemory
	}
	if l.ReplayShare <= 0 {
		l.ReplayShare = d.ReplayShare
	}
	if l.MaxLabels <= 0 || l.MaxLabels > d.MaxLabels {
		l.MaxLabels = d.MaxLabels
	}
	return l
}

// The kinds of the entries about Stations.
const (
	KindStationPoolCreated  entry.Kind = "access.station_pool.created"
	KindStationPoolServes   entry.Kind = "access.station_pool.serves_changed"
	KindStationPoolInstalls entry.Kind = "access.station_pool.installs_changed"
	KindStationCodeIssued   entry.Kind = "access.station_code.issued"
	KindStationCodeVoided   entry.Kind = "access.station_code.voided"
	KindStationJoined       entry.Kind = "access.station.joined"
	KindStationKeyRotated   entry.Kind = "access.station.key_rotated"
	KindStationRevoked      entry.Kind = "access.station.revoked"
	purposeStationJoin                 = "station join"
	delegatedCodeLife                  = time.Hour
	joinCodePrefix                     = "lwj_"
	joinCodeBytes                      = 16 + 16 + secretBytes
	stationScheme                      = "Station "
)

// stationSpecs are the kinds of the entries about Stations.
func stationSpecs() []entry.Spec {
	id := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldUUID} }
	return []entry.Spec{
		{Kind: KindStationPoolServes, Explain: "What a pool of Stations takes was changed: the pipelines and repositories it serves and what may have started their work.",
			Fields: []entry.Field{id("pool"), {Name: "serves", Type: entry.FieldInt}, {Name: "limited", Type: entry.FieldBool}, {Name: "events", Type: entry.FieldString, Max: entry.MaxStringMax}, {Name: "ids", Type: entry.FieldString, Max: entry.MaxStringMax}}},
		{Kind: KindStationPoolInstalls, Explain: "Whether the steps a pool of Stations takes may install packages was changed.", Fields: []entry.Field{id("pool"), {Name: "allowed", Type: entry.FieldBool}}},
		{Kind: KindStationPoolCreated, Explain: "A pool of Stations was made.", Fields: []entry.Field{id("pool"), {Name: "name", Type: entry.FieldString, Max: 40}}},
		{Kind: KindStationCodeIssued, Explain: "A join code for a pool of Stations was issued: how many Stations may join with it, with which labels, and until when.", Fields: []entry.Field{id("code"), id("pool"), {Name: "uses", Type: entry.FieldInt}, {Name: "labels", Type: entry.FieldInt}, {Name: "expires_at", Type: entry.FieldTime}}},
		{Kind: KindStationCodeVoided, Explain: "A join code for a pool of Stations was voided before it was used up.", Fields: []entry.Field{id("code")}},
		{Kind: KindStationJoined, Explain: "A Station joined a pool with a join code and registered its public key: the Station is the actor.", Fields: []entry.Field{id("pool"), id("code"), {Name: "labels", Type: entry.FieldInt}}},
		{Kind: KindStationKeyRotated, Explain: "A Station moved to a new key; assertions signed under the old one are refused from now on.", Fields: []entry.Field{{Name: "key_version", Type: entry.FieldInt}}},
		{Kind: KindStationRevoked, Explain: "A Station was revoked: it is refused from its next request on, and the items it held may be claimed by another Station.", Fields: []entry.Field{{Name: "items_released", Type: entry.FieldInt}}},
	}
}

// Errors of the Stations.
var (
	// ErrDelegatedCode: a join code asked for by a delegation with more than one use or more than an hour.
	ErrDelegatedCode = errors.New("access: a join code made by a delegation has one use and at most an hour")
	// ErrStationRequest: a pool name, labels, uses or a life outside what is allowed.
	ErrStationRequest = errors.New("access: the request for Stations is not valid")
	// ErrPoolExists: the Organization has a pool of that name.
	ErrPoolExists = errors.New("access: a pool of that name exists")
)

// replays remembers the ids of the assertions a server accepted, until they expire, to accept each once. The memory is bounded as a
// whole and for each principal (a Station or a replica): one that fills its own share is refused alone, and the others are served.
// A server keeps one for each kind of credential, so one kind never uses the room of the other. A full memory never forgets an id
// that is still accepted: it refuses.
type replays struct {
	mu    sync.Mutex
	seen  map[string]replay
	per   map[string]int
	max   int
	share int
}

type replay struct {
	until time.Time
	owner string
}

func newReplays(limit, share int) *replays {
	return &replays{seen: map[string]replay{}, per: map[string]int{}, max: limit, share: min(max(share, 1), limit)}
}

// take says whether the id is new for the principal, and remembers it until until. A principal at its share, or a memory at its
// limit, first forgets the ids that expired; still full, it refuses.
func (r *replays) take(owner, id string, until, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := owner + "/" + id
	if _, ok := r.seen[key]; ok {
		return false
	}
	if r.per[owner] >= r.share {
		r.forget(now, owner)
		if r.per[owner] >= r.share {
			return false
		}
	}
	if len(r.seen) >= r.max {
		r.forget(now, "")
		if len(r.seen) >= r.max {
			return false
		}
	}
	r.seen[key] = replay{until: until, owner: owner}
	r.per[owner]++
	return true
}

// forget drops the ids that expired: those of one principal, or all of them when owner is empty.
func (r *replays) forget(now time.Time, owner string) {
	for k, v := range r.seen {
		if (owner == "" || v.owner == owner) && !v.until.After(now) {
			delete(r.seen, k)
			if r.per[v.owner]--; r.per[v.owner] <= 0 {
				delete(r.per, v.owner)
			}
		}
	}
}

// Pool is a pool of Stations.
type Pool struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	// CreatedBy is the member who made it, nil when that was not recorded.
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
	// Limited is whether the pool takes only what it lists. It stays so when the list is emptied, until it is opened on purpose.
	Limited bool `json:"limited"`
	// ServesRepositories are the hosted repositories whose pipelines' work the pool takes.
	ServesRepositories []uuid.UUID `json:"serves_repositories"`
	// ServesPipelines are the pipelines whose work the pool takes, each as it read when it was listed.
	ServesPipelines []PoolPipeline `json:"serves_pipelines"`
	// ServesEvents are what may have started the work the pool takes; none: anything.
	ServesEvents []string `json:"serves_events"`
	// InstallsAllowed says the steps the pool takes may be root in their containers, where their Station makes that safe.
	InstallsAllowed bool `json:"installs_allowed"`
}

// PoolPipeline is a pipeline a pool lists, with where it read from when it was listed: the listing ends when that changes, so that
// whoever may change a pipeline does not so choose what runs on the pool.
type PoolPipeline struct {
	ID             uuid.UUID  `json:"id"`
	RepositoryURL  string     `json:"repository_url"`
	RepositoryID   *uuid.UUID `json:"repository_id,omitempty"`
	DefinitionPath string     `json:"definition_path"`
	DefaultBranch  string     `json:"default_branch"`
}

func (p PoolPipeline) source() string {
	link := ""
	if p.RepositoryID != nil {
		link = p.RepositoryID.String()
	}
	return stationrule.Source(p.RepositoryURL, link, p.DefinitionPath, p.DefaultBranch)
}

// valid says whether the pipeline is named with everything it is seen by, each of a length it can have.
func (p PoolPipeline) valid() bool {
	part := func(s string, most int) bool { return s != "" && len(s) <= most && !strings.Contains(s, "\n") }
	return p.ID != uuid.Nil && part(p.RepositoryURL, 2048) && part(p.DefinitionPath, 1024) && part(p.DefaultBranch, 255)
}

// PoolServes is what a pool is to serve: the whole of the lists. Limited is asked only to open a pool again (false, with empty lists) or
// to close one that lists nothing (true); left out, a pool that was limited, or that now lists something, is limited.
type PoolServes struct {
	Limited      *bool
	Repositories []uuid.UUID
	Pipelines    []PoolPipeline
	Events       []string
}

// columns are the two columns the list is kept in, in the order of the ids, and whether the list can be kept.
func (in PoolServes) columns() (ids []uuid.UUID, sources []string, ok bool) {
	by := map[uuid.UUID]string{}
	for _, id := range in.Repositories {
		by[id] = ""
	}
	for _, p := range in.Pipelines {
		if !p.valid() {
			return nil, nil, false
		}
		by[p.ID] = p.source()
	}
	ids = slices.SortedFunc(maps.Keys(by), func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	sources = make([]string, len(ids))
	for i, id := range ids {
		sources[i] = by[id]
	}
	_, nilID := by[uuid.Nil]
	return ids, sources, len(ids) <= maxPoolServes && !nilID && (len(ids) == 0 || in.Limited == nil || *in.Limited)
}

// The most a pool may list: the resources whose work it takes, and what may have started it.
const (
	maxPoolServes = 500
	maxPoolEvents = 7
	// idsPerEntry ids, with their commas, fit the longest field of a ledger entry.
	idsPerEntry = 6
)

var eventCode = regexp.MustCompile(`^[a-z][a-z_]{0,31}$`)

func poolOfRow(id uuid.UUID, name string, createdAt time.Time, createdBy *uuid.UUID, serves []uuid.UUID, sources []string, limited bool, events []string, installs bool) Pool {
	out := Pool{ID: id, Name: name, CreatedAt: createdAt, CreatedBy: createdBy, Limited: limited, ServesRepositories: []uuid.UUID{},
		ServesPipelines: []PoolPipeline{}, ServesEvents: append([]string{}, events...), InstallsAllowed: installs}
	for i, listed := range serves {
		if i >= len(sources) || sources[i] == "" {
			out.ServesRepositories = append(out.ServesRepositories, listed)
			continue
		}
		address, link, path, branch := stationrule.SourceParts(sources[i])
		p := PoolPipeline{ID: listed, RepositoryURL: address, DefinitionPath: path, DefaultBranch: branch}
		if at, err := uuid.Parse(link); err == nil {
			p.RepositoryID = &at
		}
		out.ServesPipelines = append(out.ServesPipelines, p)
	}
	return out
}

// SetPoolServes says whose work a pool of the Organization takes and what may have started it, replacing the lists, and records it. A
// pool that was never limited and lists nothing takes only the work of the pipelines that chose it as their own; empty events takes work
// whatever started it. Only a pool that lists a pipeline or its repository takes work that pipeline's file sends to it by name.
func (s *Service) SetPoolServes(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, pool uuid.UUID, in PoolServes) (Pool, error) {
	ids, sources, ok := in.columns()
	codes := append([]string{}, in.Events...)
	slices.Sort(codes)
	codes = slices.Compact(codes)
	if !ok || len(codes) > maxPoolEvents || slices.ContainsFunc(codes, func(c string) bool { return !eventCode.MatchString(c) }) {
		return Pool{}, ErrStationRequest
	}
	org := scope.Organization().ID()
	q := stationdb.New(tx)
	n, err := q.SetPoolServes(ctx, stationdb.SetPoolServesParams{OrgID: org, ID: pool, Serves: ids, ServesSources: sources, ServesEvents: codes,
		Open: in.Limited != nil && !*in.Limited, LimitTo: len(ids) > 0 || in.Limited != nil && *in.Limited})
	if err != nil {
		return Pool{}, err
	}
	if n == 0 {
		return Pool{}, ErrNotFound
	}
	p, err := q.GetPool(ctx, stationdb.GetPoolParams{OrgID: org, ID: pool})
	if err != nil {
		return Pool{}, err
	}
	listed := make([]string, len(ids))
	for i, id := range ids {
		listed[i] = id.String()
	}
	// Every id is named: as many entries as the list needs, each with the count of them all, and one for a list that was emptied.
	for first := 0; first == 0 || first < len(listed); first += idsPerEntry {
		if err = s.recordIn(ctx, tx, scope, entry.Entry{Kind: KindStationPoolServes, Target: entry.Ref{Kind: "station_pool", ID: pool}, Facts: map[string]any{
			"pool": pool, "serves": int64(len(ids)), "limited": p.ServesLimited, "events": strings.Join(codes, ","),
			"ids": strings.Join(listed[first:min(first+idsPerEntry, len(listed))], ","),
		}}); err != nil {
			return Pool{}, err
		}
	}
	return poolOfRow(p.ID, p.Name, p.CreatedAt, p.CreatedBy, p.Serves, p.ServesSources, p.ServesLimited, p.ServesEvents, p.InstallsAllowed), nil
}

// SetPoolInstalls says whether the steps a pool takes may install packages, and records it.
func (s *Service) SetPoolInstalls(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, pool uuid.UUID, allowed bool) (Pool, error) {
	org := scope.Organization().ID()
	q := stationdb.New(tx)
	n, err := q.SetPoolInstalls(ctx, stationdb.SetPoolInstallsParams{OrgID: org, ID: pool, Allowed: allowed})
	if err != nil {
		return Pool{}, err
	}
	if n == 0 {
		return Pool{}, ErrNotFound
	}
	p, err := q.GetPool(ctx, stationdb.GetPoolParams{OrgID: org, ID: pool})
	if err != nil {
		return Pool{}, err
	}
	return poolOfRow(p.ID, p.Name, p.CreatedAt, p.CreatedBy, p.Serves, p.ServesSources, p.ServesLimited, p.ServesEvents, p.InstallsAllowed),
		s.recordIn(ctx, tx, scope, entry.Entry{Kind: KindStationPoolInstalls, Target: entry.Ref{Kind: "station_pool", ID: pool}, Facts: map[string]any{"pool": pool, "allowed": allowed}})
}

// CreatePool makes a pool of the Organization's Stations, recorded in its ledger in the transaction given.
func (s *Service) CreatePool(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, name string) (Pool, error) {
	if !stationrule.Pool(name) {
		return Pool{}, ErrStationRequest
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Pool{}, err
	}
	org := scope.Organization().ID()
	q := stationdb.New(tx)
	pools, err := q.ListPools(ctx, stationdb.ListPoolsParams{OrgID: org, After: uuid.Nil, RowLimit: 1000})
	if err != nil {
		return Pool{}, err
	}
	for _, p := range pools {
		if p.Name == name {
			return Pool{}, ErrPoolExists
		}
	}
	if err = q.InsertPool(ctx, stationdb.InsertPoolParams{OrgID: org, ID: id, Name: name, CreatedBy: makerFrom(ctx)}); err != nil {
		return Pool{}, err
	}
	p, err := q.GetPool(ctx, stationdb.GetPoolParams{OrgID: org, ID: id})
	if err != nil {
		return Pool{}, err
	}
	return poolOfRow(p.ID, p.Name, p.CreatedAt, p.CreatedBy, p.Serves, p.ServesSources, p.ServesLimited, p.ServesEvents, p.InstallsAllowed), s.recordIn(ctx, tx, scope, entry.Entry{Kind: KindStationPoolCreated, Target: entry.Ref{Kind: "station_pool", ID: id}, Facts: map[string]any{"pool": id, "name": name}})
}

// ListPools lists the Organization's pools after a pool id, at most limit.
func ListPools(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, after uuid.UUID, limit int32) ([]Pool, error) {
	rows, err := stationdb.New(tx).ListPools(ctx, stationdb.ListPoolsParams{OrgID: scope.Organization().ID(), After: after, RowLimit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]Pool, 0, len(rows))
	for _, r := range rows {
		out = append(out, poolOfRow(r.ID, r.Name, r.CreatedAt, r.CreatedBy, r.Serves, r.ServesSources, r.ServesLimited, r.ServesEvents, r.InstallsAllowed))
	}
	return out, nil
}

// JoinCode is a join code that was issued: its text, shown once, and when it expires.
type JoinCode struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
}

// codeMaker is who a join code is recorded as made by, the delegation it was made by, and how long it lives when that says so. A code
// made by a delegation is its maker's, lets one Station join, within the hour, and ends with the delegation.
func codeMaker(ctx context.Context, uses int, life, usual time.Duration) (maker, delegation *uuid.UUID, lives time.Duration, err error) {
	a, ok := entry.ActorFrom(ctx)
	if !ok || a.Delegation == uuid.Nil {
		return makerFrom(ctx), nil, life, nil
	}
	if uses > 1 || life > delegatedCodeLife {
		return nil, nil, 0, ErrDelegatedCode
	}
	if life == 0 {
		life = min(usual, delegatedCodeLife)
	}
	return &a.OnBehalfOf, &a.Delegation, life, nil
}

// IssueJoinCode issues a one-time join code for a pool: at most uses Stations may join with it, each with the labels given, until
// life has passed (the setting's default when zero). Only its sealed verifier is stored.
func (s *Service) IssueJoinCode(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, pool uuid.UUID, labels []string, uses int, life time.Duration) (JoinCode, error) {
	l := s.stationLimits
	maker, delegation, life, err := codeMaker(ctx, uses, life, l.JoinCodeLife)
	if err != nil {
		return JoinCode{}, err
	}
	if life == 0 {
		life = l.JoinCodeLife
	}
	labels, ok := stations.Labels(labels, l.MaxLabels)
	if !ok || uses < 1 || uses > l.MaxJoinUses || uses > math.MaxInt32 || life < time.Minute || life > l.MaxJoinCodeLife {
		return JoinCode{}, ErrStationRequest
	}
	org := scope.Organization().ID()
	q := stationdb.New(tx)
	if _, err = q.GetPool(ctx, stationdb.GetPoolParams{OrgID: org, ID: pool}); tenancy.IsNoRows(err) {
		return JoinCode{}, ErrNotFound
	} else if err != nil {
		return JoinCode{}, err
	}
	id, secret, _, err := newToken()
	if err != nil {
		return JoinCode{}, err
	}
	defer clear(secret)
	sealed, err := s.keys.Seal(ctx, tx, scope, s.cols.joinCode, id, verifier(purposeStationJoin, secret))
	if err != nil {
		return JoinCode{}, err
	}
	expires := s.clock.Now().Add(life)
	if err = q.InsertJoinCode(ctx, stationdb.InsertJoinCodeParams{OrgID: org, ID: id, PoolID: pool, VerifierSealed: sealed, Labels: labels, UsesLeft: int32(uses), ExpiresAt: expires, CreatedBy: maker, DelegationID: delegation}); err != nil {
		return JoinCode{}, err
	}
	code := JoinCode{ID: id, Code: secretText(joinCodePrefix, org, id, secret), ExpiresAt: expires}
	return code, s.recordIn(ctx, tx, scope, entry.Entry{Kind: KindStationCodeIssued, Target: entry.Ref{Kind: "station_code", ID: id}, Facts: map[string]any{
		"code": id, "pool": pool, "uses": int64(uses), "labels": int64(len(labels)), "expires_at": expires,
	}})
}

// VoidJoinCode voids a join code of the Organization.
func (s *Service) VoidJoinCode(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, code uuid.UUID) error {
	n, err := stationdb.New(tx).VoidJoinCode(ctx, stationdb.VoidJoinCodeParams{OrgID: scope.Organization().ID(), ID: code, Now: s.clock.Now()})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return s.recordIn(ctx, tx, scope, stationCodeVoided(code))
}

func stationCodeVoided(code uuid.UUID) entry.Entry {
	return entry.Entry{Kind: KindStationCodeVoided, Target: entry.Ref{Kind: "station_code", ID: code}, Facts: map[string]any{"code": code}}
}

func parseJoinCode(text string) (org, id uuid.UUID, secret []byte, ok bool) {
	return parseSecretText(text, joinCodePrefix, joinCodeBytes)
}

// Joined is the identity a Station received.
type Joined struct {
	Station      uuid.UUID `json:"station"`
	Organization uuid.UUID `json:"organization"`
	Pool         uuid.UUID `json:"pool"`
	KeyVersion   int32     `json:"key_version"`
	Labels       []string  `json:"labels"`
}

// Join exchanges a join code, the Station's public key and the proof that it holds the private key (stationkey.JoinProof over the
// code) for an identity in the code's pool. Whatever is wrong (the text, the proof, the Organization, the code, its secret, its
// uses, its time) it is refused the same way, after the same comparison; each address has CodeTriesFree tries at one code, then
// one each CodeAddressEvery. The join is recorded in the Organization's ledger in the Station's name.
func (s *Service) Join(ctx context.Context, address, code, publicKey, proof string) (Joined, error) {
	org, id, secret, ok := parseJoinCode(code)
	of := ""
	if ok {
		of = id.String()
	}
	if !s.joinTries.take(address, of, s.clock.Now()) {
		s.refuse(ctx, "station_join")
		return Joined{}, errRefused
	}
	key, kerr := stationkey.DecodeKey(publicKey)
	if !ok || kerr != nil || !stationkey.VerifyJoinProof(key, code, proof) {
		sameVerifier(verifier(purposeStationJoin, make([]byte, secretBytes)), s.dummyVerifier)
		s.refuse(ctx, "station_join")
		return Joined{}, errRefused
	}
	station, err := uuid.NewV7()
	if err != nil {
		return Joined{}, err
	}
	var out Joined
	var refused error
	err = s.inOrg(actor.Station(ctx, station), org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (context.Context, []entry.Entry, error) {
		var entries []entry.Entry
		var jerr error
		out, entries, refused, jerr = s.joinIn(ctx, tx, scope, station, id, secret, key)
		if refused != nil {
			return ctx, nil, refused
		}
		return ctx, entries, jerr
	})
	if refused != nil || isRefusal(gone(err)) {
		s.refuse(ctx, "station_join")
		return Joined{}, errRefused
	}
	if err != nil {
		return Joined{}, err
	}
	s.joinTries.give(address, of, s.clock.Now())
	return out, nil
}

// codeUsable says whether a code that was read may join a Station now.
func codeUsable(ctx context.Context, tx tenancy.Tx, org uuid.UUID, row stationdb.ReadJoinCodeRow, given, kept []byte, now time.Time) (bool, error) {
	if !sameVerifier(given, kept) || row.VoidedAt != nil || row.UsesLeft < 1 || !now.Before(row.ExpiresAt) {
		return false, nil
	}
	return codeStands(ctx, tx, org, row.DelegationID, now)
}

// joinIn checks the code and makes the Station in the Organization's transaction.
func (s *Service) joinIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station, id uuid.UUID, secret []byte, key ed25519.PublicKey) (Joined, []entry.Entry, error, error) {
	org := scope.Organization().ID()
	q := stationdb.New(tx)
	row, err := q.ReadJoinCode(ctx, stationdb.ReadJoinCodeParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		sameVerifier(verifier(purposeStationJoin, secret), s.dummyVerifier)
		return Joined{}, nil, errRefused, nil
	}
	if err != nil {
		return Joined{}, nil, nil, err
	}
	plain, err := s.keys.Open(ctx, tx, scope, s.cols.joinCode, row.ID, row.VerifierSealed)
	if err != nil {
		return Joined{}, nil, nil, err
	}
	now := s.clock.Now()
	usable, err := codeUsable(ctx, tx, org, row, verifier(purposeStationJoin, secret), plain, now)
	if err != nil {
		return Joined{}, nil, nil, err
	}
	if !usable {
		return Joined{}, nil, errRefused, nil
	}
	if n, uerr := q.UseJoinCode(ctx, stationdb.UseJoinCodeParams{OrgID: org, ID: id, Now: now}); uerr != nil || n != 1 {
		return Joined{}, nil, errors.Join(errRefused, uerr), nil
	}
	if err = q.InsertStation(ctx, stationdb.InsertStationParams{OrgID: org, ID: station, PoolID: row.PoolID, JoinCodeID: id, PublicKey: key, Labels: row.Labels, Now: now, CreatedBy: row.CreatedBy}); err != nil {
		return Joined{}, nil, nil, err
	}
	if s.jobs != nil {
		for _, kind := range []string{SweepKind, LostKind, SweepItemsKind} {
			if err = s.jobs.Subscribe(ctx, tx, scope, kind); err != nil {
				return Joined{}, nil, nil, err
			}
		}
	}
	s.stationFallback.good(station) // a new Station is read before a stranger's guess
	return Joined{Station: station, Organization: org, Pool: row.PoolID, KeyVersion: 1, Labels: row.Labels},
		[]entry.Entry{{Kind: KindStationJoined, Target: entry.Ref{Kind: "station", ID: station}, Facts: map[string]any{"pool": row.PoolID, "code": id, "labels": int64(len(row.Labels))}}}, nil, nil
}

// StationInfo is a Station in a list.
type StationInfo struct {
	ID         uuid.UUID  `json:"id"`
	Pool       uuid.UUID  `json:"pool"`
	KeyVersion int32      `json:"key_version"`
	Labels     []string   `json:"labels"`
	JoinedAt   time.Time  `json:"joined_at"`
	RotatedAt  *time.Time `json:"rotated_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	SeenAt     *time.Time `json:"seen_at,omitempty"`
}

// ListStations lists the Stations of a pool after a Station id, at most limit, with when each was last seen.
func ListStations(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, pool, after uuid.UUID, limit int32) ([]StationInfo, error) {
	rows, err := stationdb.New(tx).ListStations(ctx, stationdb.ListStationsParams{OrgID: scope.Organization().ID(), PoolID: pool, After: after, RowLimit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]StationInfo, 0, len(rows))
	for _, r := range rows {
		out = append(out, StationInfo{ID: r.ID, Pool: r.PoolID, KeyVersion: r.KeyVersion, Labels: r.Labels, JoinedAt: r.JoinedAt, RotatedAt: r.RotatedAt, RevokedAt: r.RevokedAt, SeenAt: r.SeenAt})
	}
	return out, nil
}

// RevokeStation revokes a Station of the Organization: from the commit on, every request it signs is refused on every server, and
// the items it held may be claimed by another Station at once (under a larger fence, so its writes are refused). It takes the Station's
// row for update first, so it waits for the claims, renewals, finishes and hand-backs that hold it (holdStation) and is waited for by those that
// come after, which see it.
func (s *Service) RevokeStation(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station uuid.UUID) error {
	if _, err := stationdb.New(tx).LockStation(ctx, stationdb.LockStationParams{OrgID: scope.Organization().ID(), ID: station}); tenancy.IsNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	n, err := stationdb.New(tx).RevokeStation(ctx, stationdb.RevokeStationParams{OrgID: scope.Organization().ID(), ID: station, Now: s.clock.Now()})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	var released int64
	if s.queue != nil {
		if released, err = s.queue.ReleaseStation(ctx, tx, scope, station); err != nil {
			return err
		}
	}
	return s.recordIn(ctx, tx, scope, entry.Entry{Kind: KindStationRevoked, Target: entry.Ref{Kind: "station", ID: station}, Facts: map[string]any{"items_released": released}})
}

// RotateStationKey moves the calling Station to a new public key. The request's assertion, signed by the current key, names the new
// key (new_key), and proof is stationkey.RotateProof of that assertion by the new key, so each key vouches for the other. The key
// version grows: assertions signed under the old key are refused from the commit on.
func (s *Service) RotateStationKey(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, p api.Principal, assertion, proof string) (int32, error) {
	c, _, station, err := stationkey.Peek(assertion)
	if err != nil || station != p.ID || c.NewKey == "" {
		return 0, errRefused
	}
	key, err := stationkey.DecodeKey(c.NewKey)
	if err != nil || !stationkey.VerifyRotateProof(key, assertion, proof) {
		return 0, errRefused
	}
	if _, err = stationdb.New(tx).LockStation(ctx, stationdb.LockStationParams{OrgID: scope.Organization().ID(), ID: station}); tenancy.IsNoRows(err) {
		return 0, errRefused
	} else if err != nil {
		return 0, err
	}
	version, err := stationdb.New(tx).RotateStationKey(ctx, stationdb.RotateStationKeyParams{OrgID: scope.Organization().ID(), ID: station, PublicKey: key, KeyVersion: c.KeyVersion, Now: s.clock.Now()})
	if tenancy.IsNoRows(err) {
		return 0, errRefused
	}
	if err != nil {
		return 0, err
	}
	return version, s.recordIn(ctx, tx, scope, entry.Entry{Kind: KindStationKeyRotated, Target: entry.Ref{Kind: "station", ID: station}, Facts: map[string]any{"key_version": int64(version)}})
}

// stationAssertion reads the assertion of a Station's request: the Authorization header, "Station " and the token, once.
func stationAssertion(r *http.Request) (string, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return "", false
	}
	token, ok := strings.CutPrefix(values[0], stationScheme)
	return token, ok && token != ""
}

// StationAudience is what a Station's assertion must name for a request (stationkey.Audience): its method, its path and its
// canonical query. ok is false for a query no request of a Station has.
func StationAudience(r *http.Request) (audience string, ok bool) {
	audience, err := stationkey.Audience(r.Method, r.URL.EscapedPath(), r.URL.RawQuery)
	return audience, err == nil
}

// stationIdempotencyKey is the request's Idempotency-Key header, which an assertion binds; ok is false when it is sent twice.
func stationIdempotencyKey(r *http.Request) (key string, ok bool) {
	values := r.Header.Values("Idempotency-Key")
	switch len(values) {
	case 0:
		return "", true
	case 1:
		return values[0], true
	}
	return "", false
}

// readStation reads the Station an assertion names from its Organization, on every request: found is false when the Organization
// does not have it, and an Organization that is gone is a Station that is not found.
func (s *Service) readStation(ctx context.Context, org, station uuid.UUID) (row stationdb.GetStationRow, found bool, err error) {
	release, ok := s.stationFallback.take(ctx, station)
	if !ok {
		return row, false, ErrBusy
	}
	defer release()
	defer func() {
		if found {
			s.stationFallback.good(station)
		}
	}()
	err = s.door.Org(ctx, org, true, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error {
		var gerr error
		row, gerr = stationdb.New(tx).GetStation(ctx, stationdb.GetStationParams{OrgID: org, ID: station})
		if tenancy.IsNoRows(gerr) {
			return nil
		}
		found = gerr == nil
		return gerr
	})
	if isRefusal(gone(err)) {
		return row, false, nil
	}
	return row, found, err
}

// holdStation is the first thing every transaction that changes an item for a Station does: it takes a shared lock on the Station's
// row and checks, in this transaction, that the Station is not revoked and is still on the key version its request was accepted
// under. A revocation or a rotation in another transaction either committed before (and this is refused) or waits for this one; so a
// claim can never commit a lease after a revocation, and a Station revoked while its request was on its way changes nothing.
func (*Service) holdStation(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, p api.Principal) error {
	return HoldStation(ctx, tx, scope, p.ID, p.TokenRef.String())
}

// HoldStation is holdStation for a caller that holds the Station's id and the reference of its key version as text: the check of the
// queue's Units (stations.Hold), which the server gives a module's unit of work. It refuses a revoked Station, and a reference that is
// not the one of its current key version, with api.ErrUnauthenticated.
func HoldStation(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station uuid.UUID, tokenRef string) error {
	ref, err := uuid.Parse(tokenRef)
	if err != nil {
		return api.ErrUnauthenticated
	}
	row, err := stationdb.New(tx).HoldStation(ctx, stationdb.HoldStationParams{OrgID: scope.Organization().ID(), ID: station})
	if tenancy.IsNoRows(err) {
		return api.ErrUnauthenticated
	}
	if err != nil {
		return err
	}
	if row.RevokedAt != nil || stationKeyRef(station, row.KeyVersion) != ref {
		return api.ErrUnauthenticated
	}
	return nil
}

// The operations whose assertions the servers of a cell remember together, in the database: the ones a replay to another server would
// give something or move: the claim of items (it leases items, and answers them with their fences to whoever sent it) and the
// renewal of a lease (it would extend one a second time). The rest are fenced or idempotent, so a replay has no second effect.
const (
	operationClaim = "claimStationItems"
	operationRenew = "renewStationItem"
)

func sharedReplayGate(operation string) bool {
	return operation == operationClaim || operation == operationRenew
}

// authenticateStation turns a Station's signed request into its principal: the assertion verifies under the Station's current key,
// for this request's method, path and canonical query and its Idempotency-Key, within its times; the Station exists in the
// Organization the assertion names and is not revoked. It spends nothing: the order is signature, then binding, then admission, and
// the Authenticator does not read the body, so the binding of the body and the admission of the assertion (its single use, on this
// server and, for the routes of sharedReplayGate, in the database) are CheckStationBody's, made before any handler runs. Every
// refusal is the same api.ErrUnauthenticated.
func (s *Service) authenticateStation(ctx context.Context, r *http.Request) (api.Principal, error) {
	token, ok := stationAssertion(r)
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	c, org, station, err := stationkey.Peek(token)
	if err != nil || c.Type != "" {
		return api.Principal{}, api.ErrUnauthenticated
	}
	row, found, err := s.readStation(ctx, org, station)
	if err != nil {
		return api.Principal{}, err
	}
	if !found {
		return api.Principal{}, api.ErrUnauthenticated
	}
	switch _, verr := s.verifiedStation(token, row, r); {
	case errors.Is(verr, stationkey.ErrSkew):
		return api.Principal{}, api.ErrClockSkew
	case verr != nil:
		return api.Principal{}, api.ErrUnauthenticated
	}
	return api.Principal{ID: station, Kind: entry.ActorStation, Via: entry.ViaStation, TokenRef: stationKeyRef(station, row.KeyVersion), Organization: org.String()}, nil
}

func (s *Service) assertionLimits() stationkey.Limits {
	return stationkey.Limits{MaxLife: s.stationLimits.AssertionLife, MaxSkew: s.stationLimits.MaxSkew}
}

// verifiedStation checks an assertion against the Station's row and the request it came with: the signature under the Station's
// current key, the request's method, path, canonical query and Idempotency-Key, the times, the key version, and that it is not
// revoked. It does not read the body (CheckStationBody does) and takes nothing from any replay memory. The error is
// stationkey.ErrSkew only when the times are all that is wrong.
func (s *Service) verifiedStation(token string, row stationdb.GetStationRow, r *http.Request) (stationkey.Claims, error) {
	audience, queryOK := StationAudience(r)
	idem, idemOK := stationIdempotencyKey(r)
	c, err := stationkey.Verify(token, ed25519.PublicKey(row.PublicKey), audience, s.clock.Now(), s.assertionLimits())
	if !queryOK || !idemOK || !c.BindsKey(idem) || row.RevokedAt != nil || c.KeyVersion != row.KeyVersion {
		return c, errNotTheStation
	}
	return c, err
}

// errNotTheStation means that a request is not one the Station of the row may make: whatever is wrong but the times.
var errNotTheStation = errors.New("access: the assertion is not of this Station, or not for this request")

// errAdmissionExpired rolls back an admission that came after the end of the assertion's acceptance.
var errAdmissionExpired = errors.New("access: the assertion's acceptance ended before it was admitted")

// expired says whether the assertion can no longer be accepted by this server's clock: the cutoff verification uses.
func (s *Service) expired(c stationkey.Claims) bool {
	return !s.clock.Now().Before(stationkey.AcceptedUntil(c, s.assertionLimits()))
}

// claimPurge is how many expired assertions of the Organization one admission removes before it remembers its own: as many as one
// adds, and more, so what the claims leave never grows while Stations claim, whatever the sweep does.
const claimPurge = 5

// claimAssertionID names the assertion in the database: from the Station, its key version and the id the Station gave the
// assertion, so the table holds no assertion and the ids of two Stations never meet.
func claimAssertionID(station uuid.UUID, c stationkey.Claims) uuid.UUID {
	return uuid.NewSHA1(station, []byte(strconv.Itoa(int(c.KeyVersion))+"/"+c.ID))
}

// takeClaimAssertion remembers the assertion in the database until no server could accept it (stationkey.KeepUntil), on the clock
// of whichever server removes it, and says whether it was new.
func (s *Service) takeClaimAssertion(ctx context.Context, org, station uuid.UUID, c stationkey.Claims) (bool, error) {
	taken := false
	err := s.door.Org(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error {
		q := stationdb.New(tx)
		if _, err := q.PurgeClaimAssertions(ctx, stationdb.PurgeClaimAssertionsParams{OrgID: org, Now: s.clock.Now(), Batch: claimPurge}); err != nil {
			return err
		}
		n, err := q.TakeClaimAssertion(ctx, stationdb.TakeClaimAssertionParams{OrgID: org, ID: claimAssertionID(station, c), ExpiresAt: stationkey.KeepUntil(c, s.assertionLimits())})
		taken = n == 1
		if err != nil {
			return err
		}
		// The assertion was verified before this transaction began, and another server may have removed its record (its clock passed
		// the end of the record) since: a record that was not found is then no proof that the assertion was not admitted. The cutoff
		// is asked of the clock again here, after the record was made and before the transaction commits, and a late admission rolls
		// back, so the record is never made for an assertion that no server accepts any more.
		if taken && s.expired(c) {
			taken = false
			return errAdmissionExpired
		}
		return nil
	})
	if errors.Is(err, errAdmissionExpired) || isRefusal(gone(err)) {
		return false, nil
	}
	return taken, err
}

// RecheckStationStream is the API's recheck of a Station's credential while a stream it opened is open (api.StationStreamRechecker),
// and the one place a request of a Station is looked at again after it was accepted. It reads what a revocation and a rotation
// change, and only that: the Station's row, by its key, must still be there, not revoked, on the key version the principal was
// accepted under. It does not take the replay memory (the request was accepted once, which is what the memory is for, and the
// assertion has since expired), nor verify the signature again (the key it was verified under is the key of that version). The
// request must be the Station's own, so that nothing but the stream that was opened for it can use this. Whatever is wrong, the same
// api.ErrUnauthenticated.
func (s *Service) RecheckStationStream(ctx context.Context, r *http.Request, who api.Principal) error {
	token, ok := stationAssertion(r)
	if !ok || who.Kind != entry.ActorStation || who.Via != entry.ViaStation {
		return api.ErrUnauthenticated
	}
	_, org, station, err := stationkey.Peek(token)
	if err != nil || station != who.ID || org.String() != who.Organization {
		return api.ErrUnauthenticated
	}
	row, found, err := s.readStation(ctx, org, station)
	if err != nil {
		return err
	}
	if !found || row.RevokedAt != nil || stationKeyRef(station, row.KeyVersion) != who.TokenRef {
		return api.ErrUnauthenticated
	}
	return nil
}

// CheckStationBody is the API's check of the body of a Station's request and its admission (api.StationBodyChecker), made once the
// body is read and before any handler or any change of an item: the assertion that was accepted must have been signed for the digest
// of exactly these bytes (none, for a request with no body, and for a stream, which takes none); only then is it admitted, that is,
// its single use is spent: in this server's memory, and for the routes of sharedReplayGate in the database too, so that no other
// server admits it. It reads the assertion's claims only, because the signature was verified when the request was accepted. An
// assertion that was admitted stays spent if the request fails after: a retry signs a new assertion. Whatever is wrong, the same
// api.ErrUnauthenticated.
func (s *Service) CheckStationBody(ctx context.Context, r *http.Request, who api.Principal, body []byte) error {
	if who.Kind == entry.ActorRole && who.Via == entry.ViaRole {
		return s.checkRoleBody(ctx, r, who, body)
	}
	return s.checkStationBody(ctx, r, who, body)
}

// stationSigned says whether the assertion is a Station's own (no typ), for this principal and its Organization, and binds the body.
func stationSigned(c stationkey.Claims, who api.Principal, org, station uuid.UUID, body []byte) bool {
	return c.Type == "" && station == who.ID && org.String() == who.Organization && c.BindsBody(body)
}

// checkStationBody is CheckStationBody for a Station.
func (s *Service) checkStationBody(ctx context.Context, r *http.Request, who api.Principal, body []byte) error {
	token, ok := stationAssertion(r)
	if !ok || who.Kind != entry.ActorStation || who.Via != entry.ViaStation {
		return api.ErrUnauthenticated
	}
	c, org, station, err := stationkey.Peek(token)
	if err != nil || !stationSigned(c, who, org, station, body) {
		return api.ErrUnauthenticated
	}
	if s.beforeAdmission != nil {
		s.beforeAdmission("verified")
	}
	// The assertion was verified when the request was accepted, and time has passed: it is admitted only while it is still accepted.
	if s.expired(c) {
		return api.ErrUnauthenticated
	}
	// This server's memory costs nothing, so it is asked first: a request it has seen never reaches the database.
	if !s.replays.take(station.String(), c.ID, stationkey.KeepUntil(c, s.assertionLimits()), s.clock.Now()) {
		return api.ErrUnauthenticated
	}
	if sharedReplayGate(api.OperationID(ctx)) {
		if s.beforeAdmission != nil {
			s.beforeAdmission("recording")
		}
		taken, terr := s.takeClaimAssertion(ctx, org, station, c)
		if terr != nil {
			return terr
		}
		if !taken {
			return api.ErrUnauthenticated
		}
	}
	return nil
}

// stationKeyRef names the key a Station signed with, for the ledger: never the key, a stable id of the Station's key version.
func stationKeyRef(station uuid.UUID, version int32) uuid.UUID {
	return uuid.NewSHA1(station, strconv.AppendInt(nil, int64(version), 10))
}

// PermissionStationWork is the permission of the operations a Station calls: held by Stations only, never by a role.
const PermissionStationWork = "stations.work"

// authorizeStation decides for a Station: only a route of the Station's own Organization that names PermissionStationWork. A
// Station's principal is only ever made on a route that accepts a Station's credential.
func authorizeStation(p api.Principal, req api.AuthzRequest) error {
	if req.Organization.IsZero() || p.Organization != req.Organization.ID().String() || req.Permission != PermissionStationWork {
		return api.ErrDenied
	}
	return nil
}

// recordIn records an entry in the Organization's ledger in its transaction; without a recorder nothing about Stations changes.
func (s *Service) recordIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error {
	if s.rec == nil {
		return ErrConfig
	}
	return s.rec.Record(ctx, tx, scope, e)
}
