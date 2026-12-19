package access_test

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The success of the host's command, its token, its trail and its refusals by login are tested in cmd/server, where the command is
// run as the owner login; here the identity part runs on the application's login, which the database refuses a token made by the
// host, so everything that comes before the database's refusal is seen, and the refusal itself.

// issue asks for the host's token on the application's login.
func (tw *tokenWorld) issue(org uuid.UUID, reason string, life time.Duration, glass bool) (string, error) {
	return tw.a.svc.IssueOwnerToken(asOperator(tw.w.t), org, reason, life, glass)
}

// What the host asks is held to its bounds before anything is made: a reason of 1 to 200 characters, a life from a day to a week
// (a day for a break-glass token), and an Organization with exactly one Owner.
func TestAnOwnerTokenIsRefusedForABadReasonLifeOrOwner(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	for name, c := range map[string]struct {
		reason string
		life   time.Duration
		glass  bool
		want   error
	}{
		"no reason":                  {"", 0, false, access.ErrReason},
		"a long reason":              {strings.Repeat("x", 201), 0, false, access.ErrReason},
		"a short life":               {"r", time.Hour, false, access.ErrLife},
		"a long life":                {"r", access.OwnerTokenMaxLife + time.Hour, false, access.ErrLife},
		"a break-glass token of two": {"r", 2 * access.OwnerTokenLife, true, access.ErrLife},
	} {
		if _, got := tw.issue(tw.org, c.reason, c.life, c.glass); !errors.Is(got, c.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
	if _, err := tw.a.svc.AddBareMemberForTest(asOperator(t), tw.org, access.RoleOwner); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.issue(tw.org, "r", 0, false); !errors.Is(err, access.ErrNotSoleOwner) {
		t.Errorf("an Organization with two Owners: %v", err)
	}
}

// An Owner who has a way in is refused the host's token unless the host says break-glass: a live token of the Owner's grant (of any
// maker) and a passkey are each refused with their own error, and with the word the request goes on to the database, which refuses
// it on this login (the violation is the database's, not the refusal of the way in).
func TestAnOwnerTokenIsRefusedForAnOwnerWithAWayInUnlessTheHostSaysBreakGlass(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	tw.mint(t, tw.a, tw.member, access.RoleOwner, access.PersonalLife)
	if _, err := tw.issue(tw.org, "r", 0, false); !errors.Is(err, access.ErrOwnerTokenExists) {
		t.Errorf("a live token, no word: %v", err)
	}
	if _, err := tw.issue(tw.org, "r", 0, true); errors.Is(err, access.ErrOwnerTokenExists) || !tenancy.IsViolation(err) {
		t.Errorf("a live token, the word: %v", err)
	}
	beta := tw.a.org("beta").Organization().ID()
	if _, err := tw.a.svc.AddOwnerWithPasskeyForTest(asOperator(t), beta); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.issue(beta, "r", 0, false); !errors.Is(err, access.ErrOwnerCanSignIn) {
		t.Errorf("a passkey, no word: %v", err)
	}
	if _, err := tw.issue(beta, "r", 0, true); errors.Is(err, access.ErrOwnerCanSignIn) || !tenancy.IsViolation(err) {
		t.Errorf("a passkey, the word: %v", err)
	}
}

// The database takes a token made by the host from the owner login alone: the same call on the application's login (which is the
// server's own, and so any flaw in it) is refused by the database, whatever the word, makes no token and leaves nothing in the trail.
func TestTheApplicationLoginCannotMakeATokenThatSaysTheHostMadeIt(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	for _, glass := range []bool{false, true} {
		text, err := tw.issue(tw.org, "from the server", 0, glass)
		if err == nil || text != "" || !tenancy.IsViolation(err) {
			t.Fatalf("the application login made %d characters of a token: %v", len(text), err)
		}
	}
	for _, e := range tw.w.trail() {
		if e.Kind == access.KindHostTokenIssued {
			t.Errorf("the trail holds an entry of a token that was not made: %s", e.Facts)
		}
	}
	live := 0
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		live, err = access.LiveOwnerTokensForTest(ctx, tx, tw.org, tw.member.ID, tw.w.clk.Now())
		return err
	})
	if live != 0 {
		t.Errorf("%d tokens of the Owner's grant live after the refusals", live)
	}
}

// The database takes a member made by the host from the owner login alone: on the application's login (the server's own, and so any flaw
// in it) the same call is refused by the database whatever the code asks, and the Organization has no member after it.
func TestTheApplicationLoginCannotMakeAMemberThatSaysTheHostMadeIt(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	beta := tw.a.org("beta").Organization().ID()
	member, err := tw.a.svc.CreateHostOwner(asOperator(t), beta, "from the server")
	if err == nil || member != uuid.Nil || !tenancy.IsViolation(err) {
		t.Fatalf("the application login made a member of the host: %v", err)
	}
	if n := tw.a.svc.MembershipsOf(t.Context(), beta); n != 0 {
		t.Errorf("the Organization has %d memberships after the refusal", n)
	}
	if _, err = tw.a.svc.CreateHostOwner(asOperator(t), beta, ""); !errors.Is(err, access.ErrReason) {
		t.Errorf("a host's Owner with no reason: %v", err)
	}
	if _, err = tw.a.svc.CreateHostOwner(asOperator(t), tw.org, "r"); !errors.Is(err, access.ErrHasMembers) {
		t.Errorf("a host's Owner for an Organization that has a member: %v", err)
	}
}

// Two commands at once make one token: the second waits for the lock on the Owner's row that the first holds, then sees its token.
// Here the first is a transaction that holds the lock and has not yet made its token.
func TestAnOwnerTokenWaitsForTheLockOnTheOwner(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	locked, release := make(chan struct{}), make(chan struct{})
	free := sync.OnceFunc(func() { close(release) })
	defer free()
	holding := make(chan error, 1)
	go func() {
		holding <- wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			if err := access.LockOwnerForTest(ctx, tx, tw.org, tw.member.ID); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	issued := make(chan error, 1)
	go func() {
		_, err := tw.issue(tw.org, "first run of automation", 0, true)
		issued <- err
	}()
	watch := testlib.Watch(t, tw.w.url)
	for !watch.LockWaiting(t.Context()) {
		select {
		case err := <-issued:
			t.Fatalf("the command did not wait for the lock on the Owner: %v", err)
		default:
		}
		runtime.Gosched()
	}
	free()
	if err := <-holding; err != nil {
		t.Fatal(err)
	}
	if err := <-issued; !tenancy.IsViolation(err) {
		t.Errorf("the command after the lock was let go (the database refuses it on this login): %v", err)
	}
}
