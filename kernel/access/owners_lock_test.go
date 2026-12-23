package access_test

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// A change that locks the Owners locks them again later in the same transaction (the caller is held, then the change is made). A person
// who became an Owner in between must not put it into a deadlock with another change that locks the Owners.
func TestANewOwnerBetweenTwoLocksOfTheOwnersMakesNoDeadlock(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, me := s.memberMe(owner)
	const each = 6
	for i := range each - 1 {
		s.invited(owner, fmt.Sprintf("Early %d", i), "owner")
	}
	// Invited now, so that they become Owners while the first change holds the others. Ids are random: with as many new Owners as old
	// ones, some new one sorts before some old one in all but one run in some hundreds.
	var later []string
	for i := range each {
		_, text := s.inviteTo(owner, fmt.Sprintf("Later %d", i), "owner")
		later = append(later, text)
	}
	lockThem := func(ctx context.Context, tx tenancy.Tx) error {
		_, err := s.svc.ChangeRole(ctx, tx, scope, me.Member, "owner") // no change: it locks the Owners and returns
		return err
	}
	join := func() {
		for i, text := range later {
			if p, r := s.accept(newBrowser(fmt.Sprintf("192.0.2.%d", 150+i)), webauthntest.New(origin, "launchway.test"), text); p == nil {
				t.Fatalf("accept: %d %s", r.status, r.body)
			}
		}
	}
	var blocked bool
	var other func() reply
	ask := func() {
		blocked, other = w.whileWaiting(func() reply {
			if err := wall.InOrg(asMemberOf(t), scope, tenancy.Options{}, lockThem); err != nil {
				return reply{status: http.StatusConflict, body: []byte(err.Error())}
			}
			return reply{status: http.StatusOK}
		})
	}
	err := wall.InOrg(asMemberOf(t), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if err := lockThem(ctx, tx); err != nil {
			return err
		}
		join()
		ask()
		if !blocked {
			t.Error("a second change did not wait for the first")
		}
		return lockThem(ctx, tx)
	})
	if err != nil {
		t.Errorf("the first change: %v", err)
	}
	if other != nil {
		if r := other(); r.status != http.StatusOK {
			t.Errorf("the second change: %s", r.body)
		}
	}
}

// A lock of the Owners that did not take the turn first would bring the deadlock back: lockOwners is the one place that makes it.
func TestEveryLockOfTheOwnersTakesTheTurn(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no source: %v", err)
	}
	var found []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, rerr := fs.ReadFile(os.DirFS("."), name)
		if rerr != nil {
			t.Fatal(rerr)
		}
		for range strings.Count(string(source), ".LockOwners(") {
			found = append(found, name)
		}
	}
	if !slices.Equal(found, []string{"hold.go"}) {
		t.Errorf("LockOwners is called in %v: only lockOwners, in hold.go, may", found)
	}
}
