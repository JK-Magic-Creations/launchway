package access_test

import (
	"context"
	"testing"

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
