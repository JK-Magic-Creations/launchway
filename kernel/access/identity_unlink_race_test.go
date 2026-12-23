package access_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// pausing is the ledger of a server, which holds the transaction that writes an entry of one kind until it is let go.
type pausing struct {
	access.Recorder
	kind           entry.Kind
	reached, letGo chan struct{}
}

func (p pausing) Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error {
	if e.Kind == p.kind {
		p.reached <- struct{}{}
		<-p.letGo
	}
	return p.Recorder.Record(ctx, tx, scope, e)
}

// unlinkRace is a member with a linked account, a trip of a browser to sign in with it, and a server that pauses in the transaction
// that records the kind given.
func unlinkRace(t *testing.T, kind entry.Kind) (w *world, s *server, held *server, p pausing, unlink func(*server) reply, b *browser, in back) {
	t.Helper()
	w, s = newProviderWorld(t)
	_, owner, c, _, _ := w.linked(s)
	p = pausing{Recorder: w.rec, kind: kind, reached: make(chan struct{}, 1), letGo: make(chan struct{})}
	held = w.serverRecording(p)
	link := read[access.MemberIdentityList](t, s.do(owner, "GET", "/v1/access/member/identities", nil)).Identities[0].ID.String()
	unlink = func(on *server) reply { return on.do(owner, "DELETE", "/v1/access/member/identities/"+link, nil) }
	b = newBrowser("192.0.2.71")
	return w, s, held, p, unlink, b, w.signInTrip(s, b, c)
}

// A sign-in that read the link before its removal committed finds it gone once it holds the person.
func TestASignInBesideAnUnlinkThatCameFirstGetsNoSession(t *testing.T) {
	w, s, held, p, unlink, b, in := unlinkRace(t, access.KindIdentityUnlinked)
	unlinked := make(chan reply, 1)
	go func() { unlinked <- unlink(held) }()
	<-p.reached
	blocked, signIn := w.whileWaiting(func() reply { return s.finish(b, in) })
	close(p.letGo)
	must(t, <-unlinked, 204)
	if got := signIn(); !blocked || got.status != 401 || b.cookies[access.PersonCookie] != "" {
		t.Errorf("waited %v; a sign-in through an account that was being unlinked: %d %s", blocked, got.status, got.body)
	}
}

// An unlink beside a sign-in that came first waits for it, and ends the session it started.
func TestAnUnlinkBesideASignInThatCameFirstEndsItsSession(t *testing.T) {
	w, s, held, p, unlink, b, in := unlinkRace(t, access.KindIdentitySignedIn)
	signedIn := make(chan reply, 1)
	go func() { signedIn <- held.finish(b, in) }()
	<-p.reached
	blocked, unlinked := w.whileWaiting(func() reply { return unlink(s) })
	close(p.letGo)
	must(t, <-signedIn, 200)
	must(t, unlinked(), 204)
	if !blocked {
		t.Error("the unlink did not wait for the sign-in")
	}
	must(t, s.do(b, "GET", "/v1/access/member/identities", nil), 401)
}

// stopping is a transaction that stops before the first statement whose text holds the name of a query, until it is let go.
type stopping struct {
	tenancy.Tx
	before         string
	reached, letGo chan struct{}
}

func (s stopping) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "name: "+s.before+" ") {
		s.reached <- struct{}{}
		<-s.letGo
	}
	return s.Tx.QueryRow(ctx, sql, args...)
}

// removalRace is a second Owner who removes the first, who has a linked account and a trip of a browser to sign in with it.
func removalRace(t *testing.T) (w *world, s *server, remove func(wrap func(tenancy.Tx) tenancy.Tx) error, b *browser, in back) {
	t.Helper()
	w, s = newProviderWorld(t)
	scope, owner, c, _, _ := w.linked(s)
	_, one := s.memberMe(owner)
	_, _, _, two := s.invited(owner, "Second Owner", "owner")
	remove = func(wrap func(tenancy.Tx) tenancy.Tx) error {
		return wall.InOrg(asOperator(t), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			return s.svc.RemoveMember(ctx, wrap(tx), scope, two.Member, one.Member)
		})
	}
	b = newBrowser("192.0.2.72")
	return w, s, remove, b, w.signInTrip(s, b, c)
}

// A removal has deleted the member's links and not yet taken their person when a sign-in through one of them comes: neither is
// ended by the database as one of two that wait for each other, and the removal ends whatever session the sign-in started.
func TestASignInBesideARemovalThatCameFirstLeavesNoSession(t *testing.T) {
	_, s, remove, b, in := removalRace(t)
	held := stopping{before: "DeleteMembership", reached: make(chan struct{}, 1), letGo: make(chan struct{})}
	removed := make(chan error, 1)
	go func() {
		removed <- remove(func(tx tenancy.Tx) tenancy.Tx { held.Tx = tx; return held })
	}()
	<-held.reached
	signedIn := make(chan reply, 1)
	go func() { signedIn <- s.finish(b, in) }()
	// The sign-in is given the time to get as far as it can while the removal stands still.
	var got *reply
	soon, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	select {
	case r := <-signedIn:
		got = &r
	case <-soon.Done():
	}
	close(held.letGo)
	if err := <-removed; err != nil {
		t.Errorf("the removal: %v", err)
	}
	if got == nil {
		r := <-signedIn
		got = &r
	}
	if got.status != 200 && got.status != 401 {
		t.Errorf("the sign-in: %d %s", got.status, got.body)
	}
	must(t, s.do(b, "GET", "/v1/access/member/me", nil), 401)
}

// A removal beside a sign-in that came first waits for it, and ends the session it started.
func TestARemovalBesideASignInThatCameFirstEndsItsSession(t *testing.T) {
	w, s, remove, b, in := removalRace(t)
	p := pausing{Recorder: w.rec, kind: access.KindIdentitySignedIn, reached: make(chan struct{}, 1), letGo: make(chan struct{})}
	held := w.serverRecording(p)
	signedIn := make(chan reply, 1)
	go func() { signedIn <- held.finish(b, in) }()
	<-p.reached
	removed := make(chan error, 1)
	blocked, _ := w.whileWaiting(func() reply {
		removed <- remove(func(tx tenancy.Tx) tenancy.Tx { return tx })
		return reply{}
	})
	close(p.letGo)
	must(t, <-signedIn, 200)
	if err := <-removed; err != nil || !blocked {
		t.Errorf("waited %v; the removal: %v", blocked, err)
	}
	must(t, s.do(b, "GET", "/v1/access/member/me", nil), 401)
}
