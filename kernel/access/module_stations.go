package access

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/stationdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The bodies and answers of the operations on Stations. The pool, the join code, the identity and the Station in a list are the
// types of the identity part itself (Pool, JoinCode, Joined, StationInfo): their JSON is the contract's.

// StationJoin is the body of a Station's join.
type StationJoin struct {
	Code      string `json:"code"`
	PublicKey string `json:"public_key"`
	Proof     string `json:"proof"`
}

// StationPoolNew is the body of the making of a pool.
type StationPoolNew struct {
	Name string `json:"name"`
}

// StationPoolServesBody is what a pool is to serve: the whole of the lists (PoolServes).
type StationPoolServesBody struct {
	Limited            *bool          `json:"limited,omitempty"`
	ServesRepositories []uuid.UUID    `json:"serves_repositories"`
	ServesPipelines    []PoolPipeline `json:"serves_pipelines"`
	ServesEvents       []string       `json:"serves_events"`
}

// StationPoolInstallsBody is whether the steps a pool takes may install packages.
type StationPoolInstallsBody struct {
	Allowed bool `json:"allowed"`
}

// StationPoolPage is a page of pools.
type StationPoolPage struct {
	Items      []Pool  `json:"items"`
	NextCursor *string `json:"next_cursor,omitempty"`
}

// StationJoinCodeNew is the body of the issue of a join code.
type StationJoinCodeNew struct {
	Labels      []string `json:"labels,omitempty"`
	Uses        int      `json:"uses"`
	LifeSeconds int      `json:"life_seconds,omitempty"`
}

// StationPage is a page of Stations.
type StationPage struct {
	Items      []StationInfo `json:"items"`
	NextCursor *string       `json:"next_cursor,omitempty"`
}

// StationFence is the body of a renewal: the fence of the claim.
type StationFence struct {
	Fence int64 `json:"fence"`
}

// StationLease is the answer of a renewal.
type StationLease struct {
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
	// Stop asks the Station to end the work, send what it has and report it. RenewInSeconds is when it renews next.
	Stop           bool `json:"stop"`
	RenewInSeconds int  `json:"renew_in_seconds"`
	// LeaseSeconds is the length of the lease, which a Station counts on its own clock.
	LeaseSeconds int `json:"lease_seconds"`
}

// StationDrop is the body of a Station's word that it no longer works on what it held: the item and the fence of its claim, or a run of its
// program, whose earlier runs are over (and it too, when it says so), or nothing, which is everything it held.
type StationDrop struct {
	Item        *uuid.UUID `json:"item,omitempty"`
	Fence       int64      `json:"fence,omitempty"`
	Start       *uuid.UUID `json:"start,omitempty"`
	IsStartOver bool       `json:"is_start_over,omitempty"`
}

// StationDropped is the answer: how many items the Station held and holds no more.
type StationDropped struct {
	Items int64 `json:"items"`
}

// StationResult is the body of a finish.
type StationResult struct {
	Fence   int64  `json:"fence"`
	Outcome string `json:"outcome"`
	Code    string `json:"code"`
}

// StationFinished is the answer of a finish.
type StationFinished struct {
	Replayed bool `json:"replayed"`
}

// StationKeyVersion is the answer of a rotation.
type StationKeyVersion struct {
	KeyVersion int32 `json:"key_version"`
}

// StationClaimed is the data of the claimed event: the items the Station took.
type StationClaimed struct {
	Items []StationItem `json:"items"`
}

// StationItem is an item a Station claimed.
type StationItem struct {
	Item           uuid.UUID `json:"item"`
	Kind           string    `json:"kind"`
	Subject        uuid.UUID `json:"subject"`
	Fence          int64     `json:"fence"`
	Attempt        int       `json:"attempt"`
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
	RenewInSeconds int       `json:"renew_in_seconds"`
	LeaseSeconds   int       `json:"lease_seconds"`
}

// The events of the claim's stream, and the longest one claim waits when the request does not say (seconds).
const (
	eventClaimed     = "claimed"
	eventEmpty       = "empty"
	defaultClaimWait = 20
)

// registerStations binds the handlers of the Stations: the members' operations on pools, join codes and Stations, the join, which
// a Station makes with no credential but its code, and the operations a Station calls with the request it signed.
func (s *Service) registerStations(r *api.Registry) error {
	return errors.Join(
		api.Handle(r, "joinStation", s.joinStationCall),
		api.HandlePart(r, "createStationPool", s.createPoolCall),
		api.HandlePart(r, "listStationPools", s.listPoolsCall),
		api.HandlePart(r, "setStationPoolServes", s.setPoolServesCall),
		api.HandlePart(r, "setStationPoolInstalls", s.setPoolInstallsCall),
		api.HandlePart(r, "issueStationJoinCode", s.issueJoinCodeCall),
		api.HandlePart(r, "listStations", s.listStationsCall),
		api.HandlePart(r, "revokeStation", s.revokeStationCall),
		api.HandleOrgStream(r, "claimStationItems", s.claimItemsCall),
		api.HandlePart(r, "renewStationItem", s.renewItemCall),
		api.HandlePart(r, "finishStationItem", s.finishItemCall),
		api.HandlePart(r, "releaseStationItem", s.releaseItemCall),
		api.HandlePart(r, "dropStationItems", s.dropItemsCall),
		api.HandlePart(r, "rotateStationKey", s.rotateKeyCall),
		s.registerObjects(r),
	)
}

// errModuleKind refuses the finish of an item whose kind a module declared, on the kernel's route.
var errModuleKind = errors.New("access: the item is of a module's kind")

// stationAnswer turns an error of the Stations into the API's; what it does not know is answered as answer does.
func stationAnswer(err error) error {
	switch {
	case errors.Is(err, ErrDelegatedCode):
		return api.NewError("unprocessable", "A join code asked for by a delegation has one use and lives at most an hour.")
	case errors.Is(err, ErrPoolExists):
		return api.NewError("already_exists", "A pool of that name exists.")
	case errors.Is(err, ErrStationRequest), errors.Is(err, stations.ErrOutcome):
		return api.NewError("unprocessable", "The request cannot be applied.")
	case errors.Is(err, errModuleKind):
		return api.NewError("unprocessable", "This kind of work is finished through its owner's route.")
	case errors.Is(err, stations.ErrBegun):
		return api.NewError("conflict", "The work was begun: it cannot be handed back.")
	case errors.Is(err, stations.ErrFence), errors.Is(err, stations.ErrConflict):
		// One answer for every cause: an item this Station does not hold under that fence, one it finished with another result,
		// one of another Organization and one that is not there are not told apart.
		return api.NewError("conflict", "The Station does not hold this item under that fence.")
	}
	return answer(err)
}

// itemOf reads the item of the path.
func itemOf(call *api.Call) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("item"))
	if err != nil {
		return uuid.Nil, api.NewError("conflict", "The Station does not hold this item under that fence.")
	}
	return id, nil
}

// queueFor is the queue of station items, or the error of a server made without one.
func (s *Service) queueFor() (*stations.Queue, error) {
	if s.queue == nil {
		return nil, ErrConfig
	}
	return s.queue, nil
}

func (s *Service) joinStationCall(ctx context.Context, call *api.Call, in StationJoin) (Joined, error) {
	joined, err := s.Join(ctx, call.ClientAddress(), in.Code, in.PublicKey, in.Proof)
	if err != nil {
		return Joined{}, answer(err)
	}
	call.SetStatus(200)
	return joined, nil
}

func (s *Service) createPoolCall(ctx context.Context, call *api.PartCall, in StationPoolNew) (Pool, error) {
	pool, err := s.CreatePool(ctx, call.Tx, call.Scope, in.Name)
	if err != nil {
		return Pool{}, stationAnswer(err)
	}
	pool.CreatedAt = pool.CreatedAt.UTC()
	call.SetStatus(201)
	return pool, nil
}

func (s *Service) setPoolServesCall(ctx context.Context, call *api.PartCall, in StationPoolServesBody) (Pool, error) {
	// Who is listed may run code on the pool's machines, with what they can reach: a provider's word is not enough (IAM-68).
	if err := provedByPasskeyCaller(call.Principal); err != nil {
		return Pool{}, stationAnswer(err)
	}
	id, err := uuid.Parse(call.Path("pool"))
	if err != nil {
		return Pool{}, stationAnswer(ErrNotFound)
	}
	pool, err := s.SetPoolServes(ctx, call.Tx, call.Scope, id,
		PoolServes{Limited: in.Limited, Repositories: in.ServesRepositories, Pipelines: in.ServesPipelines, Events: in.ServesEvents})
	if err != nil {
		return Pool{}, stationAnswer(err)
	}
	pool.CreatedAt = pool.CreatedAt.UTC()
	return pool, nil
}

func (s *Service) setPoolInstallsCall(ctx context.Context, call *api.PartCall, in StationPoolInstallsBody) (Pool, error) {
	// Allowing installs gives whoever may push a branch root in a container on the pool's machines: a decision, proved as one.
	if err := provedByPasskeyCaller(call.Principal); err != nil {
		return Pool{}, stationAnswer(err)
	}
	id, err := uuid.Parse(call.Path("pool"))
	if err != nil {
		return Pool{}, stationAnswer(ErrNotFound)
	}
	pool, err := s.SetPoolInstalls(ctx, call.Tx, call.Scope, id, in.Allowed)
	if err != nil {
		return Pool{}, stationAnswer(err)
	}
	pool.CreatedAt = pool.CreatedAt.UTC()
	return pool, nil
}

// afterOf reads the id a cursor of a list of ids holds.
func afterOf(page api.PageRequest) (uuid.UUID, error) {
	if len(page.After) != 1 {
		return uuid.Nil, nil
	}
	after, err := uuid.Parse(page.After[0])
	if err != nil {
		return uuid.Nil, api.ErrCursor
	}
	return after, nil
}

func (*Service) listPoolsCall(ctx context.Context, call *api.PartCall, _ api.None) (StationPoolPage, error) {
	page, err := call.Page()
	if err != nil {
		return StationPoolPage{}, err
	}
	after, err := afterOf(page)
	if err != nil {
		return StationPoolPage{}, err
	}
	rows, err := ListPools(ctx, call.Tx, call.Scope, after, page.Fetch())
	if err != nil {
		return StationPoolPage{}, err
	}
	items, next, err := api.Paginate(page, rows, func(p Pool) []string { return []string{p.ID.String()} })
	if err != nil {
		return StationPoolPage{}, err
	}
	out := StationPoolPage{Items: make([]Pool, 0, len(items)), NextCursor: next}
	for _, p := range items {
		p.CreatedAt = p.CreatedAt.UTC()
		out.Items = append(out.Items, p)
	}
	return out, nil
}

// StationJoinCodeAnswer is the answer of the issue of a join code. The code is in the first answer only: a retry under the same
// Idempotency-Key is answered from the retry record, which never holds it, with what is not secret and a note.
type StationJoinCodeAnswer struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
	Uses      int       `json:"uses"`
	Note      string    `json:"note,omitempty"`
}

// joinCodeRetryNote is what a retry of the issue of a join code is told in place of the code.
const joinCodeRetryNote = "The code is shown once, in the first answer to this request, and is not kept anywhere it could be shown again. Issue another if it was lost."

func (s *Service) issueJoinCodeCall(ctx context.Context, call *api.PartCall, in StationJoinCodeNew) (StationJoinCodeAnswer, error) {
	// What joins outlives every session, so a provider's word is not enough (IAM-68).
	if err := provedByPasskeyCaller(call.Principal); err != nil {
		return StationJoinCodeAnswer{}, stationAnswer(err)
	}
	pool, err := uuid.Parse(call.Path("pool"))
	if err != nil {
		return StationJoinCodeAnswer{}, stationAnswer(ErrNotFound)
	}
	code, err := s.IssueJoinCode(ctx, call.Tx, call.Scope, pool, in.Labels, in.Uses, time.Duration(in.LifeSeconds)*time.Second)
	if err != nil {
		return StationJoinCodeAnswer{}, stationAnswer(err)
	}
	expires := code.ExpiresAt.UTC()
	// The retry record of an Idempotency-Key is sealed, but whoever may open it can read a redeemable code: it keeps only this.
	if err = api.KeepAnswerAs(call.Call, StationJoinCodeAnswer{ID: code.ID, ExpiresAt: expires, Uses: in.Uses, Note: joinCodeRetryNote}); err != nil {
		return StationJoinCodeAnswer{}, err
	}
	call.SetStatus(201)
	return StationJoinCodeAnswer{ID: code.ID, Code: code.Code, ExpiresAt: expires, Uses: in.Uses}, nil
}

func (*Service) listStationsCall(ctx context.Context, call *api.PartCall, _ api.None) (StationPage, error) {
	pool, err := uuid.Parse(call.Path("pool"))
	if err != nil {
		return StationPage{}, stationAnswer(ErrNotFound)
	}
	page, err := call.Page()
	if err != nil {
		return StationPage{}, err
	}
	after, err := afterOf(page)
	if err != nil {
		return StationPage{}, err
	}
	rows, err := ListStations(ctx, call.Tx, call.Scope, pool, after, page.Fetch())
	if err != nil {
		return StationPage{}, err
	}
	items, next, err := api.Paginate(page, rows, func(st StationInfo) []string { return []string{st.ID.String()} })
	if err != nil {
		return StationPage{}, err
	}
	out := StationPage{Items: make([]StationInfo, 0, len(items)), NextCursor: next}
	for _, st := range items {
		st.JoinedAt = st.JoinedAt.UTC()
		out.Items = append(out.Items, st)
	}
	return out, nil
}

func (s *Service) revokeStationCall(ctx context.Context, call *api.PartCall, _ api.None) (api.None, error) {
	id, err := uuid.Parse(call.Path("station"))
	if err != nil {
		return api.None{}, stationAnswer(ErrNotFound)
	}
	if err = s.RevokeStation(ctx, call.Tx, call.Scope, id); err != nil {
		return api.None{}, stationAnswer(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

// claimItemsCall is the stream of a claim: the Station's pool and labels are read once, in a piece of work of their own, and each
// attempt to claim is another, so that nothing holds a transaction while the Station waits (stations.Waiters.Wait). The wait ends
// with the claim's items, or with none, and the stream closes: the Station asks again. What the stream rechecks while it waits (the
// Station's credential, the Organization, the permission) is the API's (api.StationStreamRechecker).
func (s *Service) claimItemsCall(ctx context.Context, call *api.StreamCall, st *api.Stream) error {
	queue, err := s.queueFor()
	if err != nil {
		return err
	}
	station := call.Principal.ID
	limit, ok := call.QueryInt("limit")
	if !ok {
		limit = 1
	}
	seconds, ok := call.QueryInt("wait")
	if !ok {
		seconds = defaultClaimWait
	}
	start := uuid.Nil
	if text, given := call.Header("Station-Start"); given {
		if start, err = uuid.Parse(text); err != nil {
			return api.NewError("invalid_request", "Station-Start is the id of a run of the Station's program.")
		}
	}
	var org uuid.UUID
	var row stationdb.GetStationRow
	if err = api.PartWork(ctx, call, false, func(ctx context.Context, c *api.PartCall) error {
		var gerr error
		org = c.Scope.Organization().ID()
		if gerr = s.holdStation(ctx, c.Tx, c.Scope, call.Principal); gerr != nil {
			return gerr
		}
		if row, gerr = stationdb.New(c.Tx).GetStation(ctx, stationdb.GetStationParams{OrgID: org, ID: station}); gerr != nil {
			return gerr
		}
		return queue.Seen(ctx, c.Tx, c.Scope, station)
	}); err != nil {
		return err
	}
	claim := func(ctx context.Context) ([]stations.Claim, error) {
		var got []stations.Claim
		cerr := api.PartWork(ctx, call, false, func(ctx context.Context, c *api.PartCall) error {
			var qerr error
			got, qerr = s.claimIn(ctx, c.Tx, c.Scope, call.Principal, start, limit)
			return qerr
		})
		return got, cerr
	}
	var got []stations.Claim
	if seconds == 0 || s.waiters == nil {
		got, err = claim(ctx)
	} else {
		want := stations.Want{Org: org, Pool: row.PoolID, Station: station, Labels: row.Labels}
		got, err = s.waiters.Wait(ctx, want, time.Duration(seconds)*time.Second, claim)
	}
	if err != nil {
		return err
	}
	if len(got) == 0 {
		return st.Send(eventEmpty, struct{}{})
	}
	out := StationClaimed{Items: make([]StationItem, 0, len(got))}
	for _, c := range got {
		out.Items = append(out.Items, StationItem{Item: c.Item, Kind: c.Kind, Subject: c.Subject, Fence: c.Fence, Attempt: c.Attempt, LeaseExpiresAt: c.LeaseExpires.UTC(), RenewInSeconds: renewSeconds(queue), LeaseSeconds: leaseSeconds(queue)})
	}
	return st.Send(eventClaimed, out)
}

// renewIn, finishIn, releaseIn and claimIn are what each operation of a Station does in the transaction of its unit of work: hold the
// Station's row first (holdStation), note that it was seen, and change the item. They take the principal the request was accepted
// for, so a Station revoked or moved to another key since is refused in this transaction, not only when it was accepted.
func (s *Service) renewIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, p api.Principal, item uuid.UUID, fence int64) (stations.Renewal, error) {
	queue, err := s.queueFor()
	if err != nil {
		return stations.Renewal{}, err
	}
	if err = s.holdStation(ctx, tx, scope, p); err != nil {
		return stations.Renewal{}, err
	}
	if err = queue.Seen(ctx, tx, scope, p.ID); err != nil {
		return stations.Renewal{}, err
	}
	return queue.Renew(ctx, tx, scope, p.ID, item, fence)
}

func (s *Service) finishIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, p api.Principal, item uuid.UUID, in StationResult) (stations.Finished, error) {
	queue, err := s.queueFor()
	if err != nil {
		return stations.Finished{}, err
	}
	if err = s.holdStation(ctx, tx, scope, p); err != nil {
		return stations.Finished{}, err
	}
	if err = queue.Seen(ctx, tx, scope, p.ID); err != nil {
		return stations.Finished{}, err
	}
	// The owner of a module's kind records its finish in its own unit of work (stations.Units.FinishIn); this route does not.
	if st, gerr := queue.Get(ctx, tx, scope, item); gerr == nil {
		if _, owned := queue.ModuleOf(st.Kind); owned {
			return stations.Finished{}, errModuleKind
		}
	} else if !errors.Is(gerr, stations.ErrNotFound) {
		return stations.Finished{}, gerr
	}
	return queue.Finish(ctx, tx, scope, p.ID, item, in.Fence, in.Outcome, in.Code)
}

func (s *Service) releaseIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, p api.Principal, item uuid.UUID, fence int64) error {
	queue, err := s.queueFor()
	if err != nil {
		return err
	}
	if err = s.holdStation(ctx, tx, scope, p); err != nil {
		return err
	}
	if err = queue.Seen(ctx, tx, scope, p.ID); err != nil {
		return err
	}
	return queue.Release(ctx, tx, scope, p.ID, item, fence)
}

func (s *Service) claimIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, p api.Principal, start uuid.UUID, want int) ([]stations.Claim, error) {
	queue, err := s.queueFor()
	if err != nil {
		return nil, err
	}
	if err = s.holdStation(ctx, tx, scope, p); err != nil {
		return nil, err
	}
	return queue.Claim(ctx, tx, scope, stations.Claimer{Station: p.ID, Start: start}, want)
}

func (s *Service) renewItemCall(ctx context.Context, call *api.PartCall, in StationFence) (StationLease, error) {
	item, err := itemOf(call.Call)
	if err != nil {
		return StationLease{}, err
	}
	queue, err := s.queueFor()
	if err != nil {
		return StationLease{}, err
	}
	got, err := s.renewIn(ctx, call.Tx, call.Scope, call.Principal, item, in.Fence)
	if err != nil {
		return StationLease{}, stationAnswer(err)
	}
	return StationLease{LeaseExpiresAt: got.LeaseExpires.UTC(), Stop: got.Stop, RenewInSeconds: renewSeconds(queue), LeaseSeconds: int(got.Lease / time.Second)}, nil
}

// renewSeconds is how many seconds a Station waits before it renews the lease of an item, one at least.
func renewSeconds(q *stations.Queue) int { return max(1, int(q.Limits().RenewEvery/time.Second)) }

// leaseSeconds is how long a lease lasts, in whole seconds, rounded down so that a Station never counts on more than it has.
func leaseSeconds(q *stations.Queue) int { return int(q.Limits().Lease / time.Second) }

// dropIn is what the Station's word does in the transaction of its unit of work, as the operations above.
func (s *Service) dropIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, p api.Principal, what stations.Dropped) (int64, error) {
	queue, err := s.queueFor()
	if err != nil {
		return 0, err
	}
	if err = s.holdStation(ctx, tx, scope, p); err != nil {
		return 0, err
	}
	if err = queue.Seen(ctx, tx, scope, p.ID); err != nil {
		return 0, err
	}
	return queue.Drop(ctx, tx, scope, p.ID, what)
}

func (s *Service) dropItemsCall(ctx context.Context, call *api.PartCall, in StationDrop) (StationDropped, error) {
	if (in.Item != nil) != (in.Fence > 0) || in.Item != nil && in.Start != nil || in.IsStartOver && in.Start == nil {
		return StationDropped{}, api.NewError("unprocessable", "Name the item and its fence, or a run of the program, or nothing for everything the Station held.")
	}
	var what stations.Dropped
	if in.Item != nil {
		what = stations.Dropped{Item: *in.Item, Fence: in.Fence}
	}
	if in.Start != nil {
		what.Start, what.IsStartOver = *in.Start, in.IsStartOver
	}
	n, err := s.dropIn(ctx, call.Tx, call.Scope, call.Principal, what)
	if err != nil {
		return StationDropped{}, stationAnswer(err)
	}
	return StationDropped{Items: n}, nil
}

func (s *Service) finishItemCall(ctx context.Context, call *api.PartCall, in StationResult) (StationFinished, error) {
	item, err := itemOf(call.Call)
	if err != nil {
		return StationFinished{}, err
	}
	done, err := s.finishIn(ctx, call.Tx, call.Scope, call.Principal, item, in)
	if err != nil {
		return StationFinished{}, stationAnswer(err)
	}
	return StationFinished{Replayed: done.Replayed}, nil
}

func (s *Service) releaseItemCall(ctx context.Context, call *api.PartCall, _ api.None) (api.None, error) {
	item, err := itemOf(call.Call)
	if err != nil {
		return api.None{}, err
	}
	fence, ok := call.QueryInt("fence")
	if !ok {
		return api.None{}, stationAnswer(stations.ErrFence)
	}
	if err = s.releaseIn(ctx, call.Tx, call.Scope, call.Principal, item, int64(fence)); err != nil {
		return api.None{}, stationAnswer(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (s *Service) rotateKeyCall(ctx context.Context, call *api.PartCall, _ Empty) (StationKeyVersion, error) {
	header, _ := call.Header("Authorization")
	proof, _ := call.Header("Station-Key-Proof")
	assertion, ok := strings.CutPrefix(header, stationScheme)
	if !ok {
		return StationKeyVersion{}, api.ErrUnauthenticated
	}
	version, err := s.RotateStationKey(ctx, call.Tx, call.Scope, call.Principal, assertion, proof)
	if err != nil {
		return StationKeyVersion{}, answer(err)
	}
	return StationKeyVersion{KeyVersion: version}, nil
}
