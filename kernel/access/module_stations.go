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
		api.HandlePart(r, "issueStationJoinCode", s.issueJoinCodeCall),
		api.HandlePart(r, "listStations", s.listStationsCall),
		api.HandlePart(r, "revokeStation", s.revokeStationCall),
		api.HandleOrgStream(r, "claimStationItems", s.claimItemsCall),
		api.HandlePart(r, "renewStationItem", s.renewItemCall),
		api.HandlePart(r, "finishStationItem", s.finishItemCall),
		api.HandlePart(r, "releaseStationItem", s.releaseItemCall),
		api.HandlePart(r, "rotateStationKey", s.rotateKeyCall),
	)
}

// stationAnswer turns an error of the Stations into the API's; what it does not know is answered as answer does.
func stationAnswer(err error) error {
	switch {
	case errors.Is(err, ErrPoolExists):
		return api.NewError("already_exists", "A pool of that name exists.")
	case errors.Is(err, ErrStationRequest), errors.Is(err, stations.ErrOutcome):
		return api.NewError("unprocessable", "The request cannot be applied.")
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

func (s *Service) issueJoinCodeCall(ctx context.Context, call *api.PartCall, in StationJoinCodeNew) (JoinCode, error) {
	pool, err := uuid.Parse(call.Path("pool"))
	if err != nil {
		return JoinCode{}, stationAnswer(ErrNotFound)
	}
	code, err := s.IssueJoinCode(ctx, call.Tx, call.Scope, pool, in.Labels, in.Uses, time.Duration(in.LifeSeconds)*time.Second)
	if err != nil {
		return JoinCode{}, stationAnswer(err)
	}
	code.ExpiresAt = code.ExpiresAt.UTC()
	call.SetStatus(201)
	return code, nil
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
	var org uuid.UUID
	var row stationdb.GetStationRow
	if err = api.PartWork(ctx, call, false, func(ctx context.Context, c *api.PartCall) error {
		var gerr error
		org = c.Scope.Organization().ID()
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
			got, qerr = queue.Claim(ctx, c.Tx, c.Scope, station, limit)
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
		out.Items = append(out.Items, StationItem{Item: c.Item, Kind: c.Kind, Subject: c.Subject, Fence: c.Fence, Attempt: c.Attempt, LeaseExpiresAt: c.LeaseExpires.UTC()})
	}
	return st.Send(eventClaimed, out)
}

// seen notes the request of the Station in the queue, at most once a period.
func seen(ctx context.Context, queue *stations.Queue, call *api.PartCall) error {
	return queue.Seen(ctx, call.Tx, call.Scope, call.Principal.ID)
}

func (s *Service) renewItemCall(ctx context.Context, call *api.PartCall, in StationFence) (StationLease, error) {
	queue, err := s.queueFor()
	if err != nil {
		return StationLease{}, err
	}
	item, err := itemOf(call.Call)
	if err != nil {
		return StationLease{}, err
	}
	if err = seen(ctx, queue, call); err != nil {
		return StationLease{}, err
	}
	until, err := queue.Renew(ctx, call.Tx, call.Scope, call.Principal.ID, item, in.Fence)
	if err != nil {
		return StationLease{}, stationAnswer(err)
	}
	return StationLease{LeaseExpiresAt: until.UTC()}, nil
}

func (s *Service) finishItemCall(ctx context.Context, call *api.PartCall, in StationResult) (StationFinished, error) {
	queue, err := s.queueFor()
	if err != nil {
		return StationFinished{}, err
	}
	item, err := itemOf(call.Call)
	if err != nil {
		return StationFinished{}, err
	}
	if err = seen(ctx, queue, call); err != nil {
		return StationFinished{}, err
	}
	done, err := queue.Finish(ctx, call.Tx, call.Scope, call.Principal.ID, item, in.Fence, in.Outcome, in.Code)
	if err != nil {
		return StationFinished{}, stationAnswer(err)
	}
	return StationFinished{Replayed: done.Replayed}, nil
}

func (s *Service) releaseItemCall(ctx context.Context, call *api.PartCall, _ api.None) (api.None, error) {
	queue, err := s.queueFor()
	if err != nil {
		return api.None{}, err
	}
	item, err := itemOf(call.Call)
	if err != nil {
		return api.None{}, err
	}
	fence, ok := call.QueryInt("fence")
	if !ok {
		return api.None{}, stationAnswer(stations.ErrFence)
	}
	if err = seen(ctx, queue, call); err != nil {
		return api.None{}, err
	}
	if err = queue.Release(ctx, call.Tx, call.Scope, call.Principal.ID, item, int64(fence)); err != nil {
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
