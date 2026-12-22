package access

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// The bodies and answers of the operations on role servers. The same eleven operations are offered twice: inside an Organization,
// for the servers it runs itself (a member with a permission of its role; the changes are made in the request's own transaction and
// recorded in the Organization's ledger), and under /v1/installation, for the servers the platform runs (an operator; the changes
// are recorded in the installation's trail). Both call the same operations of roleOps.

// RoleServerNew is the body of the registration of a role server.
type RoleServerNew struct {
	Role string `json:"role"`
	Name string `json:"name"`
}

// RoleJoinCodeNew is the body of the issue of a join code.
type RoleJoinCodeNew struct {
	Uses        int32 `json:"uses"`
	LifeSeconds int   `json:"life_seconds,omitempty"`
}

// RoleReplicaConfirm is the body of a confirmation: the fingerprint the person read on the role server.
type RoleReplicaConfirm struct {
	Fingerprint string `json:"fingerprint"`
}

// RoleJoin is the body of an enrollment.
type RoleJoin struct {
	Code      string   `json:"code"`
	PublicKey string   `json:"public_key"`
	Proof     string   `json:"proof"`
	Role      string   `json:"role"`
	Versions  []string `json:"versions"`
}

// RoleServerView is a role server in an answer: the owner is left out for a server the platform runs.
type RoleServerView struct {
	ID           uuid.UUID  `json:"id"`
	Role         string     `json:"role"`
	Name         string     `json:"name"`
	RunBy        string     `json:"run_by"`
	Owner        *uuid.UUID `json:"owner,omitempty"`
	State        string     `json:"state"`
	GrantVersion int64      `json:"grant_version"`
	Version      int64      `json:"version"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	RevokeReason string     `json:"revoke_reason,omitempty"`
}

// RoleReplicaView is a replica in an answer: what is not yet set is left out.
type RoleReplicaView struct {
	ID              uuid.UUID  `json:"id"`
	Server          uuid.UUID  `json:"server"`
	Fingerprint     string     `json:"fingerprint"`
	KeyVersion      int32      `json:"key_version"`
	KeyExpiresAt    time.Time  `json:"key_expires_at"`
	State           string     `json:"state"`
	Versions        []string   `json:"versions"`
	Version         int64      `json:"version"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	ConfirmedAt     *time.Time `json:"confirmed_at,omitempty"`
	ConfirmedByKind string     `json:"confirmed_by_kind,omitempty"`
	ConfirmedBy     *uuid.UUID `json:"confirmed_by,omitempty"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
	RevokeReason    string     `json:"revoke_reason,omitempty"`
}

// RoleServerPage is a page of role servers.
type RoleServerPage struct {
	Items      []RoleServerView `json:"items"`
	NextCursor *string          `json:"next_cursor,omitempty"`
}

// RoleReplicaPage is a page of replicas.
type RoleReplicaPage struct {
	Items      []RoleReplicaView `json:"items"`
	NextCursor *string           `json:"next_cursor,omitempty"`
}

// RoleJoinCodeAnswer is the answer of the issue of a join code. The code is in the first answer only: a retry under the same
// Idempotency-Key is answered from the retry record, which never holds it, with what is not secret and a note.
type RoleJoinCodeAnswer struct {
	ID        uuid.UUID `json:"id"`
	Server    uuid.UUID `json:"server"`
	Code      string    `json:"code,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
	Uses      int       `json:"uses"`
	Note      string    `json:"note,omitempty"`
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func roleServerView(r RoleServer) RoleServerView {
	v := RoleServerView{ID: r.ID, Role: r.Role, Name: r.Name, RunBy: r.RunBy, State: r.State, GrantVersion: r.GrantVersion, Version: r.Version,
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(), RevokedAt: utc(r.RevokedAt), RevokeReason: r.RevokeReason}
	if r.Owner != uuid.Nil {
		owner := r.Owner
		v.Owner = &owner
	}
	return v
}

func roleReplicaView(r RoleReplica) RoleReplicaView {
	v := RoleReplicaView{ID: r.ID, Server: r.Server, Fingerprint: r.Fingerprint, KeyVersion: r.KeyVersion, KeyExpiresAt: r.KeyExpiresAt.UTC(), State: r.State,
		Versions: r.Versions, Version: r.Version, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(), ConfirmedAt: utc(r.ConfirmedAt),
		ConfirmedByKind: r.ConfirmedByKind, RevokedAt: utc(r.RevokedAt), RevokeReason: r.RevokeReason}
	if v.Versions == nil {
		v.Versions = []string{}
	}
	if r.ConfirmedBy != uuid.Nil {
		by := r.ConfirmedBy
		v.ConfirmedBy = &by
	}
	return v
}

// roleAnswer turns an error of the role servers into the API's.
func roleAnswer(err error) error {
	switch {
	case errors.Is(err, ErrRoleExists):
		return api.NewError("already_exists", "A server of that role and name exists.")
	case errors.Is(err, ErrRoleRequest), errors.Is(err, ErrRoleLimit), errors.Is(err, ErrRoleFingerprint):
		return roleUnprocessable(err)
	case errors.Is(err, ErrRoleEntriesOff):
		return api.NewError("conflict", "The installation is not recording a replica's own acts yet. Rotate the key after the rollout is complete.")
	case errors.Is(err, ErrRoleState):
		return api.NewError("conflict", "The server or replica is not in a state that allows this.")
	case errors.Is(err, ErrRoleActor):
		return api.NewError("forbidden", "This kind of caller may not do this to a role server.")
	}
	return answer(err)
}

// roleUnprocessable says what is wrong in words that tell nothing the caller may not know.
func roleUnprocessable(err error) error {
	switch {
	case errors.Is(err, ErrRoleLimit):
		return api.NewError("unprocessable", "The owner or the server holds as many records as it may. Revoke what is not used, or wait for the sweep.")
	case errors.Is(err, ErrRoleFingerprint):
		return api.NewError("unprocessable", "The fingerprint is not the one of the replica's key.")
	}
	return api.NewError("unprocessable", "The request cannot be applied.")
}

// registerRoles binds the handlers of the role servers: the members' operations inside an Organization, the operator's under the
// installation, and the join, which a replica makes with no credential but its code.
func (s *Service) registerRoles(r *api.Registry) error {
	return errors.Join(
		api.Handle(r, "joinRole", s.joinRoleCall),
		// The replica's own, with its signed call.
		api.Handle(r, "getRoleSelf", s.getRoleSelfCall),
		api.Handle(r, "rotateRoleKey", s.rotateRoleKeyCall),
		// Inside an Organization.
		api.HandlePart(r, "createRoleServer", orgRole(s, createRoleServerCall)),
		api.HandlePart(r, "listRoleServers", orgRole(s, listRoleServersCall)),
		api.HandlePart(r, "getRoleServer", orgRole(s, getRoleServerCall)),
		api.HandlePart(r, "revokeRoleServer", orgRole(s, revokeRoleServerCall)),
		api.HandlePart(r, "issueRoleJoinCode", orgRole(s, issueRoleJoinCodeCall)),
		api.HandlePart(r, "voidRoleJoinCode", orgRole(s, voidRoleJoinCodeCall)),
		api.HandlePart(r, "listRoleReplicas", orgRole(s, listRoleReplicasCall)),
		api.HandlePart(r, "getRoleReplica", orgRole(s, getRoleReplicaCall)),
		api.HandlePart(r, "confirmRoleReplica", orgRole(s, confirmRoleReplicaCall)),
		api.HandlePart(r, "rejectRoleReplica", orgRole(s, rejectRoleReplicaCall)),
		api.HandlePart(r, "revokeRoleReplica", orgRole(s, revokeRoleReplicaCall)),
		api.HandlePart(r, "rejectPendingRoleReplicas", orgRole(s, rejectPendingRoleReplicasCall)),
		// Under the installation.
		api.Handle(r, "createInstallationRoleServer", installRole(s, createRoleServerCall)),
		api.Handle(r, "listInstallationRoleServers", installRole(s, listRoleServersCall)),
		api.Handle(r, "getInstallationRoleServer", installRole(s, getRoleServerCall)),
		api.Handle(r, "revokeInstallationRoleServer", installRole(s, revokeRoleServerCall)),
		api.Handle(r, "issueInstallationRoleJoinCode", installRole(s, issueRoleJoinCodeCall)),
		api.Handle(r, "voidInstallationRoleJoinCode", installRole(s, voidRoleJoinCodeCall)),
		api.Handle(r, "listInstallationRoleReplicas", installRole(s, listRoleReplicasCall)),
		api.Handle(r, "getInstallationRoleReplica", installRole(s, getRoleReplicaCall)),
		api.Handle(r, "confirmInstallationRoleReplica", installRole(s, confirmRoleReplicaCall)),
		api.Handle(r, "rejectInstallationRoleReplica", installRole(s, rejectRoleReplicaCall)),
		api.Handle(r, "revokeInstallationRoleReplica", installRole(s, revokeRoleReplicaCall)),
		api.Handle(r, "rejectPendingInstallationRoleReplicas", installRole(s, rejectPendingRoleReplicasCall)),
	)
}

// roleID reads an id of the path.
func roleID(call *api.Call, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path(name))
	if err != nil {
		return uuid.Nil, ErrNotFound
	}
	return id, nil
}

// roleHandler is the body of an operation on role servers, the same inside an Organization and under the installation: the
// operations of the owner the request is for, and the call.
type roleHandler[In, Out any] func(ctx context.Context, o roleOps, call *api.Call, in In) (Out, error)

// orgRole makes the handler of an operation inside an Organization: the operations run in the request's own transaction.
func orgRole[In, Out any](s *Service, h roleHandler[In, Out]) func(ctx context.Context, call *api.PartCall, in In) (Out, error) {
	return func(ctx context.Context, call *api.PartCall, in In) (Out, error) {
		out, err := h(ctx, s.roleOpsIn(call.Tx, call.Scope), call.Call, in)
		return out, roleAnswer(err)
	}
}

// installRole makes the handler of an operation under the installation: the operations of the platform's own servers, each in a
// transaction of its own.
func installRole[In, Out any](s *Service, h roleHandler[In, Out]) func(ctx context.Context, call *api.Call, in In) (Out, error) {
	return func(ctx context.Context, call *api.Call, in In) (Out, error) {
		out, err := h(ctx, s.ownRoleOps(uuid.Nil), call, in)
		return out, roleAnswer(err)
	}
}

func (s *Service) joinRoleCall(ctx context.Context, call *api.Call, in RoleJoin) (RoleJoined, error) {
	joined, err := s.JoinRole(ctx, call.ClientAddress(), in.Code, in.PublicKey, in.Proof, in.Role, in.Versions)
	if err != nil {
		return RoleJoined{}, answer(err)
	}
	joined.KeyExpiresAt = joined.KeyExpiresAt.UTC()
	call.SetStatus(200)
	return joined, nil
}

func createRoleServerCall(ctx context.Context, o roleOps, call *api.Call, in RoleServerNew) (RoleServerView, error) {
	runBy := RunByPlatform
	if o.owner != uuid.Nil {
		runBy = RunByCustomer
	}
	srv, err := o.register(ctx, in.Role, in.Name, runBy)
	if err != nil {
		return RoleServerView{}, err
	}
	call.SetStatus(201)
	return roleServerView(srv), nil
}

func listRoleServersCall(ctx context.Context, o roleOps, call *api.Call, _ api.None) (RoleServerPage, error) {
	page, err := call.Page()
	if err != nil {
		return RoleServerPage{}, err
	}
	after, err := afterOf(page)
	if err != nil {
		return RoleServerPage{}, err
	}
	rows, err := o.list(ctx, after, page.Fetch())
	if err != nil {
		return RoleServerPage{}, err
	}
	items, next, err := api.Paginate(page, rows, func(r RoleServer) []string { return []string{r.ID.String()} })
	if err != nil {
		return RoleServerPage{}, err
	}
	out := RoleServerPage{Items: make([]RoleServerView, 0, len(items)), NextCursor: next}
	for _, r := range items {
		out.Items = append(out.Items, roleServerView(r))
	}
	return out, nil
}

func getRoleServerCall(ctx context.Context, o roleOps, call *api.Call, _ api.None) (RoleServerView, error) {
	id, err := roleID(call, "server")
	if err != nil {
		return RoleServerView{}, err
	}
	srv, err := o.get(ctx, id)
	return roleServerView(srv), err
}

func revokeRoleServerCall(ctx context.Context, o roleOps, call *api.Call, _ api.None) (RoleServerView, error) {
	id, err := roleID(call, "server")
	if err != nil {
		return RoleServerView{}, err
	}
	srv, err := o.revokeServer(ctx, id)
	return roleServerView(srv), err
}

func issueRoleJoinCodeCall(ctx context.Context, o roleOps, call *api.Call, in RoleJoinCodeNew) (RoleJoinCodeAnswer, error) {
	// What joins outlives every session, so a provider's word is not enough (IAM-68).
	if err := provedByPasskeyCaller(call.Principal); err != nil {
		return RoleJoinCodeAnswer{}, err
	}
	server, err := roleID(call, "server")
	if err != nil {
		return RoleJoinCodeAnswer{}, err
	}
	code, err := o.issue(ctx, server, in.Uses, time.Duration(in.LifeSeconds)*time.Second)
	if err != nil {
		return RoleJoinCodeAnswer{}, err
	}
	expires := code.ExpiresAt.UTC()
	// The retry record of an Idempotency-Key is sealed, but whoever may open it can read a redeemable code: it keeps only this.
	if err = api.KeepAnswerAs(call, RoleJoinCodeAnswer{ID: code.ID, Server: server, ExpiresAt: expires, Uses: int(in.Uses), Note: joinCodeRetryNote}); err != nil {
		return RoleJoinCodeAnswer{}, err
	}
	call.SetStatus(201)
	return RoleJoinCodeAnswer{ID: code.ID, Server: server, Code: code.Code, ExpiresAt: expires, Uses: int(in.Uses)}, nil
}

func voidRoleJoinCodeCall(ctx context.Context, o roleOps, call *api.Call, _ api.None) (api.None, error) {
	id, err := roleID(call, "code")
	if err != nil {
		return api.None{}, err
	}
	if err = o.void(ctx, id); err != nil {
		return api.None{}, err
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func listRoleReplicasCall(ctx context.Context, o roleOps, call *api.Call, _ api.None) (RoleReplicaPage, error) {
	server, err := roleID(call, "server")
	if err != nil {
		return RoleReplicaPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return RoleReplicaPage{}, err
	}
	after, err := afterOf(page)
	if err != nil {
		return RoleReplicaPage{}, err
	}
	rows, err := o.listReplicas(ctx, server, after, page.Fetch())
	if err != nil {
		return RoleReplicaPage{}, err
	}
	items, next, err := api.Paginate(page, rows, func(r RoleReplica) []string { return []string{r.ID.String()} })
	if err != nil {
		return RoleReplicaPage{}, err
	}
	out := RoleReplicaPage{Items: make([]RoleReplicaView, 0, len(items)), NextCursor: next}
	for _, r := range items {
		out.Items = append(out.Items, roleReplicaView(r))
	}
	return out, nil
}

func getRoleReplicaCall(ctx context.Context, o roleOps, call *api.Call, _ api.None) (RoleReplicaView, error) {
	id, err := roleID(call, "replica")
	if err != nil {
		return RoleReplicaView{}, err
	}
	rep, err := o.getReplica(ctx, id)
	return roleReplicaView(rep), err
}

func confirmRoleReplicaCall(ctx context.Context, o roleOps, call *api.Call, in RoleReplicaConfirm) (RoleReplicaView, error) {
	// What joins outlives every session, so a provider's word is not enough (IAM-68).
	if err := provedByPasskeyCaller(call.Principal); err != nil {
		return RoleReplicaView{}, err
	}
	id, err := roleID(call, "replica")
	if err != nil {
		return RoleReplicaView{}, err
	}
	rep, err := o.confirm(ctx, id, in.Fingerprint)
	return roleReplicaView(rep), err
}

func rejectRoleReplicaCall(ctx context.Context, o roleOps, call *api.Call, _ api.None) (RoleReplicaView, error) {
	id, err := roleID(call, "replica")
	if err != nil {
		return RoleReplicaView{}, err
	}
	rep, err := o.reject(ctx, id)
	return roleReplicaView(rep), err
}

func revokeRoleReplicaCall(ctx context.Context, o roleOps, call *api.Call, _ api.None) (RoleReplicaView, error) {
	id, err := roleID(call, "replica")
	if err != nil {
		return RoleReplicaView{}, err
	}
	rep, err := o.revoke(ctx, id)
	return roleReplicaView(rep), err
}

// RoleReplicasRejected is the answer of the refusal of every pending replica of a server.
type RoleReplicasRejected struct {
	Rejected int64 `json:"rejected"`
}

func rejectPendingRoleReplicasCall(ctx context.Context, o roleOps, call *api.Call, _ api.None) (RoleReplicasRejected, error) {
	id, err := roleID(call, "server")
	if err != nil {
		return RoleReplicasRejected{}, err
	}
	n, err := o.rejectPending(ctx, id)
	return RoleReplicasRejected{Rejected: n}, err
}

func (s *Service) getRoleSelfCall(ctx context.Context, call *api.Call, _ api.None) (RoleSelf, error) {
	self, err := s.SelfRole(ctx, call.Principal)
	if err != nil {
		return RoleSelf{}, roleAnswer(err)
	}
	return self, nil
}

func (s *Service) rotateRoleKeyCall(ctx context.Context, call *api.Call, _ Empty) (RoleKeyVersion, error) {
	header, _ := call.Header("Authorization")
	proof, _ := call.Header("Role-Key-Proof")
	assertion, ok := strings.CutPrefix(header, roleScheme)
	if !ok {
		return RoleKeyVersion{}, api.ErrUnauthenticated
	}
	version, err := s.RotateRoleKey(ctx, call.Principal, assertion, proof)
	if err != nil {
		return RoleKeyVersion{}, roleAnswer(err)
	}
	return RoleKeyVersion{KeyVersion: version}, nil
}
