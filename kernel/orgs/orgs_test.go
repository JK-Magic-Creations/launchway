package orgs_test

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/orgs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/profile"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

const origin = "https://launchway.test"

// refuser is a participant of deletions that refuses while it is told to.
type refuser struct{ on atomic.Bool }

func (*refuser) Name() string { return "holder" }

func (r *refuser) Refuse(context.Context, tenancy.Scope) error {
	if r.on.Load() {
		return tenancy.Refused(errors.New("a hold is in place"))
	}
	return nil
}

func (*refuser) Erase(context.Context, *tenancy.Erasure) (bool, error) { return true, nil }

// people stands for the identity part: it issues an invitation until it is told the Organization has a member, queues the notices
// it is given and records them in the ledgers when told to deliver, refuses a notice or a deletion's warning while it is told to
// (as a failure inside the transaction of the change), and counts the Organizations it was told are being deleted.
type people struct {
	signedOut atomic.Bool
	recorder  *records.Recorder
	cell      *admin.Cell
	member    atomic.Bool
	refuse    atomic.Bool
	issued    atomic.Int32
	gone      atomic.Int32
	mu        sync.Mutex
	queued    []access.Notice
}

var errRefusedHere = errors.New("refused by the test")

func (p *people) Notify(_ context.Context, _ tenancy.Tx, n access.Notice) error {
	if p.refuse.Load() {
		return errRefusedHere
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.queued = append(p.queued, n)
	return nil
}

func (p *people) DeliverNotices(ctx context.Context) error {
	p.mu.Lock()
	queued := p.queued
	p.queued = nil
	p.mu.Unlock()
	for _, n := range queued {
		org, err := p.cell.GetByID(ctx, n.Org)
		if err != nil {
			return err
		}
		scope := admin.OrgScope(org)
		if err = admin.Operate(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			return p.recorder.Record(ctx, tx, scope, entry.Entry{Kind: n.Kind, Target: n.Target, Facts: n.Facts})
		}); err != nil {
			return err
		}
	}
	return nil
}

func (p *people) OrganizationGoneIn(context.Context, tenancy.Tx, uuid.UUID) error {
	if p.refuse.Load() {
		return errRefusedHere
	}
	p.gone.Add(1)
	return nil
}

// HoldOperator refuses once the operator has signed out.
func (p *people) HoldOperator(context.Context, tenancy.Tx) error {
	if p.signedOut.Load() {
		return api.ErrUnauthenticated
	}
	return nil
}

func (*people) Owners(_ context.Context, org uuid.UUID) ([]uuid.UUID, error) {
	return []uuid.UUID{org}, nil
}

func (p *people) IssueFirstOwnerInvitation(_ context.Context, org uuid.UUID) (access.Invitation, error) {
	if p.member.Load() {
		return access.Invitation{}, access.ErrHasMembers
	}
	n := p.issued.Add(1)
	return access.Invitation{Link: "lwi_" + org.String() + "-" + strconv.Itoa(int(n))}, nil
}

func (p *people) CreateHostOwner(_ context.Context, _ uuid.UUID, _ string) (uuid.UUID, error) {
	if p.member.Load() {
		return uuid.Nil, access.ErrHasMembers
	}
	p.member.Store(true)
	return uuid.New(), nil
}

type world struct {
	t       *testing.T
	cell    *admin.Cell
	svc     *orgs.Service
	ids     *people
	holder  *refuser
	ctx     context.Context
	clk     *clock.Fake
	rec     *records.Recorder
	keys    *crypt.Service
	catalog tenancy.Scope
}

func newWorld(t *testing.T) *world {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC))
	holder := &refuser{}
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{holder}, Erase: true})
	keys := crypttest.NewWith(t, crypttest.Ring(t), clk, func(c *crypt.Config) { c.Directory = keystore.NewDirectory() })
	reg := entry.NewRegistry()
	if err := errors.Join(api.DeclareKinds(reg), access.DeclareKinds(reg), orgs.DeclareKinds(reg)); err != nil {
		t.Fatal(err)
	}
	catalog := wall.NewOrganization(t, cell, "catalog")
	rec, err := records.New(t.Context(), reg, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
		return wall.InOrg(ctx, catalog, tenancy.Options{ReadOnly: true}, fn)
	}, entry.WithClock(clk))
	if err != nil {
		t.Fatal(err)
	}
	ids := &people{recorder: rec, cell: cell}
	profiles, err := profile.New(keys)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := orgs.New(orgs.Config{Cell: cell, Keys: keys, Profiles: profiles, Access: ids, Recorder: rec, Origin: origin, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	ctx := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	return &world{t: t, cell: cell, svc: svc, ids: ids, holder: holder, ctx: ctx, catalog: catalog, clk: clk, rec: rec, keys: keys}
}

// kinds counts the kinds of the committed entries of an Organization's ledger.
func (w *world) kinds(org tenancy.Organization) map[entry.Kind]int {
	w.t.Helper()
	scope := admin.OrgScope(org)
	out := map[entry.Kind]int{}
	err := wall.InOrg(w.t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		from, until := records.SearchWindow(time.Now()) // the database records entries at its own time
		rows, err := records.List(ctx, tx, scope, records.Query{From: from, Until: until, Limit: records.MaxPageSize})
		for _, r := range rows {
			out[r.Kind]++
		}
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

// trailKinds counts the kinds of the installation's trail that are about the Organization, in an operator's name.
func (w *world) trailKinds(org uuid.UUID) map[string]int {
	w.t.Helper()
	all, err := w.cell.Trail(w.t.Context(), uuid.Nil, 1000)
	if err != nil {
		w.t.Fatal(err)
	}
	out := map[string]int{}
	for _, e := range all {
		if e.SubjectOrg == org && e.ActorKind == string(entry.ActorOperator) {
			out[e.Kind]++
		}
	}
	return out
}

// An operator creates an Organization with its keys, its name and its first Owner's invitation, recorded in the trail and in the
// Organization's ledger; a retry with the key returns the same Organization and a new link, and the key cannot make another.
func TestAnOperatorCreatesAnOrganizationOnceWithItsInvitation(t *testing.T) {
	w := newWorld(t)
	first, err := w.svc.Create(w.ctx, uuid.New(), "acme", "Acme", "create-acme-1")
	if err != nil {
		t.Fatal(err)
	}
	link := w.svc.Link(first.Invitation)
	if !strings.HasPrefix(link, origin+"/join#lwi_") {
		t.Errorf("the link: %s", link)
	}
	by := uuid.New()
	one, err := w.svc.Create(w.ctx, by, "beta", "Beta", "create-beta-1")
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.svc.Create(w.ctx, by, "beta", "Beta", "create-beta-1")
	if err != nil || again.Organization.ID() != one.Organization.ID() || again.Invitation.Link == one.Invitation.Link {
		t.Errorf("a retry: %v, same Organization %v", err, again.Organization.ID() == one.Organization.ID())
	}
	if _, err = w.svc.Create(w.ctx, by, "gamma", "Gamma", "create-beta-1"); !errors.Is(err, tenancy.ErrConflict) {
		t.Errorf("the key for another slug: %v", err)
	}
	kinds := w.kinds(one.Organization)
	if kinds[orgs.KindCreated] != 1 || w.ids.issued.Load() != 3 {
		t.Errorf("the ledger: %v, %d invitations", kinds, w.ids.issued.Load())
	}
	if n := len(w.trailKinds(first.Organization.ID())); n == 0 {
		t.Error("the trail does not name the operator's creation")
	}
}

// An operator who has signed out while a request of theirs was under way changes nothing: each step asks in the transaction of the change,
// and so does a create that is tried again and finds the row it made.
func TestAnOperatorWhoSignedOutChangesNothing(t *testing.T) {
	w := newWorld(t)
	by := uuid.New()
	made, err := w.svc.Create(w.ctx, by, "acme", "Acme", "create-acme-1")
	if err != nil {
		t.Fatal(err)
	}
	id := made.Organization.ID()
	steps := map[string]func() error{
		"create":           func() error { _, serr := w.svc.Create(w.ctx, by, "beta", "Beta", "create-beta-1"); return serr },
		"create, repeated": func() error { _, serr := w.svc.Create(w.ctx, by, "acme", "Other", "create-acme-1"); return serr },
		"suspend":          func() error { _, serr := w.svc.Suspend(w.ctx, id, "billing"); return serr },
		"delete":           func() error { _, serr := w.svc.BeginDeletion(w.ctx, id); return serr },
	}
	w.ids.signedOut.Store(true)
	for name, step := range steps {
		if serr := step(); !errors.Is(serr, api.ErrUnauthenticated) {
			t.Errorf("%s: %v", name, serr)
		}
	}
	if o, gerr := w.svc.Get(w.ctx, id); gerr != nil || o.State() != tenancy.Active {
		t.Errorf("the Organization is %v, %v", o.State(), gerr)
	}
	w.ids.signedOut.Store(false)
	if _, err = w.svc.Suspend(w.ctx, id, "billing"); err != nil {
		t.Fatal(err)
	}
	w.ids.signedOut.Store(true)
	if _, err = w.svc.Resume(w.ctx, id, "resolved"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Errorf("resume: %v", err)
	}
}

// The host makes an Organization with its Owner in place of an invitation; the same slug run again goes on to the Owner the first run
// did not make (the key is the slug's), and once the Owner exists a run is refused with the word of a member, not as a lost Owner.
func TestTheHostCreatesAnOrganizationAndItsOwnerAndGoesOnWhereItStopped(t *testing.T) {
	w := newWorld(t)
	w.ids.member.Store(true)
	if _, _, err := w.svc.CreateByHost(w.ctx, "acme", "Acme", "first run"); !errors.Is(err, access.ErrHasMembers) {
		t.Fatalf("an Organization that has a member: %v", err)
	}
	w.ids.member.Store(false)
	org, member, err := w.svc.CreateByHost(w.ctx, "acme", "Acme", "first run")
	if err != nil || member == uuid.Nil || org.Slug() != "acme" {
		t.Fatalf("the run that went on: %v, %v", org, err)
	}
	if _, _, err = w.svc.CreateByHost(w.ctx, "acme", "Acme", "again"); !errors.Is(err, access.ErrHasMembers) {
		t.Errorf("a run after the Owner was made: %v", err)
	}
	if got := w.kinds(org)[orgs.KindCreated]; got != 1 {
		t.Errorf("%d notices of the creation, want one", got)
	}
	if w.ids.issued.Load() != 0 {
		t.Error("an invitation was issued for the host's Organization")
	}
	if _, _, err = w.svc.CreateByHost(w.ctx, "Not A Slug", "Acme", "bad"); err == nil {
		t.Error("a bad slug was accepted")
	}
}

// The notice of each change for the Organization's ledger is written in the transaction of the change: when it cannot be, the
// change is not made, so no change commits without its notice and no notice is lost between the two.
func TestEveryChangeOfAnOrganizationCommitsWithItsNoticeOrNotAtAll(t *testing.T) {
	w := newWorld(t)
	w.ids.refuse.Store(true)
	if _, err := w.svc.Create(w.ctx, uuid.New(), "acme", "Acme", "create-acme-1"); !errors.Is(err, errRefusedHere) {
		t.Fatalf("a create whose notice fails: %v", err)
	}
	if _, err := w.cell.GetBySlug(t.Context(), "acme"); !errors.Is(err, tenancy.ErrNotFound) {
		t.Errorf("the Organization was made without its notice: %v", err)
	}
	w.ids.refuse.Store(false)
	c, err := w.svc.Create(w.ctx, uuid.New(), "acme", "Acme", "create-acme-1")
	if err != nil {
		t.Fatal(err)
	}
	id := c.Organization.ID()
	w.ids.refuse.Store(true)
	for name, step := range map[string]func() (tenancy.Organization, error){
		"suspend":        func() (tenancy.Organization, error) { return w.svc.Suspend(w.ctx, id, "billing") },
		"begin deletion": func() (tenancy.Organization, error) { return w.svc.BeginDeletion(w.ctx, id) },
	} {
		if _, err = step(); !errors.Is(err, errRefusedHere) {
			t.Errorf("%s whose notice fails: %v", name, err)
		}
		if o, gerr := w.svc.Get(w.ctx, id); gerr != nil || o.State() != tenancy.Active {
			t.Errorf("%s changed the state without its notice: %s %v", name, o.State(), gerr)
		}
	}
	w.ids.refuse.Store(false)
	if _, err = w.svc.Suspend(w.ctx, id, "billing"); err != nil {
		t.Fatal(err)
	}
	w.ids.refuse.Store(true)
	if _, err = w.svc.Resume(w.ctx, id, "resolved"); !errors.Is(err, errRefusedHere) {
		t.Errorf("resume whose notice fails: %v", err)
	}
	if o, gerr := w.svc.Get(w.ctx, id); gerr != nil || o.State() != tenancy.Suspended {
		t.Errorf("resume changed the state without its notice: %s %v", o.State(), gerr)
	}
	if kinds := w.kinds(c.Organization); kinds[orgs.KindCreated] != 1 || kinds[orgs.KindSuspended] != 1 || kinds[orgs.KindResumed] != 0 {
		t.Errorf("the ledger: %v", kinds)
	}
}

// A suspension or a resumption takes a reason from the closed list, refuses any other before anything changes, and tells the
// Organization in its ledger.
func TestASuspensionTakesAReasonFromTheListAndTellsTheOrganization(t *testing.T) {
	w := newWorld(t)
	c, err := w.svc.Create(w.ctx, uuid.New(), "acme", "Acme", "create-acme-1")
	if err != nil {
		t.Fatal(err)
	}
	id := c.Organization.ID()
	if _, err = w.svc.Suspend(w.ctx, id, "because"); !errors.Is(err, orgs.ErrReason) {
		t.Errorf("a reason off the list: %v", err)
	}
	if o, gerr := w.svc.Get(w.ctx, id); gerr != nil || o.State() != tenancy.Active {
		t.Errorf("after a refused suspension: %s %v", o.State(), gerr)
	}
	if o, serr := w.svc.Suspend(w.ctx, id, "billing"); serr != nil || o.State() != tenancy.Suspended {
		t.Fatalf("suspend: %v", serr)
	}
	if o, rerr := w.svc.Resume(w.ctx, id, "resolved"); rerr != nil || o.State() != tenancy.Active {
		t.Fatalf("resume: %v", rerr)
	}
	kinds := w.kinds(c.Organization)
	if kinds[orgs.KindSuspended] != 1 || kinds[orgs.KindResumed] != 1 {
		t.Errorf("the ledger: %v", kinds)
	}
}

// A deletion a participant refuses changes nothing and says it was refused; one that begins ends the members' sessions, and its
// status says when it is done.
func TestADeletionIsRefusedWhileAParticipantRefusesAndFollowedToItsEnd(t *testing.T) {
	w := newWorld(t)
	c, err := w.svc.Create(w.ctx, uuid.New(), "acme", "Acme", "create-acme-1")
	if err != nil {
		t.Fatal(err)
	}
	id := c.Organization.ID()
	if _, err = w.svc.DeletionStatus(w.ctx, id); !errors.Is(err, tenancy.ErrInvalidState) {
		t.Errorf("the status of a deletion that has not begun: %v", err)
	}
	w.holder.on.Store(true)
	if _, err = w.svc.BeginDeletion(w.ctx, id); !errors.Is(err, tenancy.ErrDeletionRefused) {
		t.Fatalf("a refused deletion: %v", err)
	}
	if o, gerr := w.svc.Get(w.ctx, id); gerr != nil || o.State() != tenancy.Active {
		t.Errorf("after a refused deletion: %s %v", o.State(), gerr)
	}
	w.holder.on.Store(false)
	if w.ids.gone.Load() != 0 {
		t.Error("the members' sessions were stopped for a refused deletion")
	}
	if _, err = w.svc.BeginDeletion(w.ctx, id); err != nil {
		t.Fatal(err)
	}
	if w.ids.gone.Load() != 1 {
		t.Error("the members' sessions go on once the deletion has begun")
	}
	if d, derr := w.svc.DeletionStatus(w.ctx, id); derr != nil || d.Done {
		t.Errorf("while deleting: %+v %v", d, derr)
	}
	for done := false; !done; {
		if done, err = wall.SweepBatches(t.Context(), w.cell, id, 100); err != nil {
			t.Fatal(err)
		}
	}
	if d, derr := w.svc.DeletionStatus(w.ctx, id); derr != nil || !d.Done {
		t.Errorf("once deleted: %+v %v", d, derr)
	}
}

// The first Owner's invitation is issued again only while the Organization has no member.
func TestTheFirstOwnersInvitationIsIssuedAgainOnlyWithoutMembers(t *testing.T) {
	w := newWorld(t)
	c, err := w.svc.Create(w.ctx, uuid.New(), "acme", "Acme", "create-acme-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.svc.ReissueInvitation(w.ctx, c.Organization.ID()); err != nil {
		t.Errorf("with no member: %v", err)
	}
	w.ids.member.Store(true)
	if _, err = w.svc.ReissueInvitation(w.ctx, c.Organization.ID()); !errors.Is(err, access.ErrHasMembers) {
		t.Errorf("with a member: %v", err)
	}
}
