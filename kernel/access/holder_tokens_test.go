package access_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// tokenIsLive says whether the token's row is not revoked.
func (tw *tokenWorld) tokenIsLive(t testing.TB, id uuid.UUID) bool {
	t.Helper()
	var row access.TokenRow
	err := wall.InOrg(t.Context(), tw.scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		row, err = access.TokenRowForTest(ctx, tx, tw.org, id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return row.RevokedAt == nil
}

// A service account never holds the role of an Owner or of the one that manages people: the identity part refuses it with its own
// error, before the database's check would, so a caller is told why and not that the server failed.
func TestAServiceAccountsTokenIsNeverOfAnOwnerOrPeopleAdminRole(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	for _, role := range []string{access.RoleOwner, "people_admin"} {
		if _, err := tw.tryMint(t, tw.a, tw.service, role, access.ServiceLife); !errors.Is(err, access.ErrTokenRole) {
			t.Errorf("a service token of the role %s: %v", role, err)
		}
	}
	for _, role := range []string{"viewer", "developer"} {
		if _, err := tw.tryMint(t, tw.a, tw.service, role, access.ServiceLife); err != nil {
			t.Errorf("a service token of the role %s: %v", role, err)
		}
	}
	if _, err := tw.tryMint(t, tw.a, tw.member, access.RoleOwner, access.PersonalLife); err != nil {
		t.Errorf("a member's token of the role owner: %v", err)
	}
}

// A mint that is under way and the disabling of its holder that comes beside it are taken one after the other: the disabling waits
// for the mint's lock on the holder, then ends the token the mint wrote. Without the lock the disabling finishes first, sees no
// token and leaves the new one alive for a holder that is gone.
func TestAMintBesideTheDisablingOfItsHolderLeavesNoLiveToken(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	minted, release := make(chan access.Minted), make(chan struct{})
	free := sync.OnceFunc(func() { close(release) })
	defer free()
	mintDone := make(chan error, 1)
	go func() {
		mintDone <- wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			m, err := tw.a.svc.MintToken(ctx, tx, tw.scope, access.NewToken{Holder: tw.service, Name: "ci", Role: "developer", Life: access.ServiceLife, CreatedByKind: access.MadeByMember, CreatedBy: tw.member.ID})
			if err != nil {
				return err
			}
			minted <- m
			<-release
			return nil
		})
	}()
	m := <-minted
	disabled := make(chan error, 1)
	go func() {
		disabled <- wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := tw.a.svc.DisableServiceAccount(ctx, tx, tw.scope, tw.service.ID)
			return err
		})
	}()
	watch := testlib.Watch(t, tw.w.url)
	for !watch.LockWaiting(t.Context()) {
		select {
		case err := <-disabled:
			t.Fatalf("the disabling did not wait for the mint that holds its holder: %v", err)
		default:
		}
		runtime.Gosched()
	}
	free()
	if err := <-mintDone; err != nil {
		t.Fatal(err)
	}
	if err := <-disabled; err != nil {
		t.Fatal(err)
	}
	if tw.tokenIsLive(t, m.ID) {
		t.Error("a token written beside the disabling of its holder is still live")
	}
}

// The same for a member: a change of role beside a mint waits for the mint's lock on the member and ends the new token, so a token
// is never live under a role other than the one it was made for.
func TestAMintBesideAChangeOfItsMembersRoleLeavesNoLiveToken(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	other, err := tw.a.svc.AddBareMemberForTest(asOperator(t), tw.org, access.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	holder := access.TokenHolder{Kind: access.HolderMember, ID: other}
	minted, release := make(chan access.Minted), make(chan struct{})
	free := sync.OnceFunc(func() { close(release) })
	defer free()
	mintDone := make(chan error, 1)
	go func() {
		mintDone <- wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			m, err := tw.a.svc.MintToken(ctx, tx, tw.scope, access.NewToken{Holder: holder, Name: "laptop", Role: "owner", Life: access.PersonalLife, CreatedByKind: access.MadeByMember, CreatedBy: other})
			if err != nil {
				return err
			}
			minted <- m
			<-release
			return nil
		})
	}()
	m := <-minted
	changed := make(chan error, 1)
	go func() {
		changed <- wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := tw.a.svc.ChangeRole(ctx, tx, tw.scope, other, access.RoleViewer)
			return err
		})
	}()
	watch := testlib.Watch(t, tw.w.url)
	for !watch.LockWaiting(t.Context()) {
		select {
		case err := <-changed:
			t.Fatalf("the change of role did not wait for the mint that holds the member: %v", err)
		default:
		}
		runtime.Gosched()
	}
	free()
	if err := <-mintDone; err != nil {
		t.Fatal(err)
	}
	if err := <-changed; err != nil {
		t.Fatal(err)
	}
	if tw.tokenIsLive(t, m.ID) {
		t.Error("a token written beside a change of its member's role is still live")
	}
}

// A change of a member's role ends the member's tokens, every one of them and no other member's, and records each.
func TestAChangeOfARolesEndsTheMembersTokensAndNoOnesElse(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	other, err := tw.a.svc.AddBareMemberForTest(asOperator(t), tw.org, access.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	holder := access.TokenHolder{Kind: access.HolderMember, ID: other}
	mine := []uuid.UUID{tw.mint(t, tw.a, holder, "owner", access.PersonalLife).ID, tw.mint(t, tw.a, holder, "viewer", access.PersonalLife).ID}
	theirs := tw.mint(t, tw.a, tw.member, "viewer", access.PersonalLife).ID
	service := tw.mint(t, tw.a, tw.service, "viewer", access.ServiceLife).ID
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := tw.a.svc.ChangeRole(ctx, tx, tw.scope, other, access.RoleViewer)
		return err
	})
	for _, id := range mine {
		if tw.tokenIsLive(t, id) {
			t.Errorf("a token of a member whose role changed is live")
		}
	}
	if !tw.tokenIsLive(t, theirs) || !tw.tokenIsLive(t, service) {
		t.Error("a change of one member's role ended another holder's token")
	}
	if n := tw.w.ledgerKinds(tw.scope)[access.KindTokenRevoked]; n != 2 {
		t.Errorf("%d revocations recorded", n)
	}
	// A change to the role the member has already ends nothing.
	again := tw.mint(t, tw.a, holder, "viewer", access.PersonalLife).ID
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := tw.a.svc.ChangeRole(ctx, tx, tw.scope, other, access.RoleViewer)
		return err
	})
	if !tw.tokenIsLive(t, again) {
		t.Error("a change to the role a member has ended its token")
	}
}

// The identity part itself refuses a service account of the role of an Owner or of the one that manages people, with its own error.
func TestAServiceAccountOfAnOwnerRoleIsRefusedByTheIdentityPart(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	for _, role := range []string{access.RoleOwner, "people_admin", "root"} {
		err := wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := tw.a.svc.CreateServiceAccount(ctx, tx, tw.scope, access.AccountService, "rooted", role)
			return err
		})
		if !errors.Is(err, access.ErrTokenRole) {
			t.Errorf("an account of the role %s: %v", role, err)
		}
	}
}

// tokensOf lists the tokens a holder has, as the list route reads them.
func (tw *tokenWorld) tokensOf(t testing.TB, h access.TokenHolder) []access.TokenInfo {
	t.Helper()
	var out []access.TokenInfo
	err := wall.InOrg(t.Context(), tw.scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		out, err = access.ListHolderTokens(ctx, tx, tw.scope, h, uuid.Nil, 200)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// mintMany makes n tokens of the holder in one transaction, and returns the error of the first that fails.
func (tw *tokenWorld) mintMany(t testing.TB, h access.TokenHolder, n int, life time.Duration) error {
	t.Helper()
	return wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		for range n {
			if _, err := tw.a.svc.MintToken(ctx, tx, tw.scope, access.NewToken{Holder: h, Name: "bulk", Role: "viewer", Life: life, CreatedByKind: access.MadeByMember, CreatedBy: tw.member.ID}); err != nil {
				return err
			}
		}
		return nil
	})
}

// A mint is held to the holder's role as it is under the lock: a change of role that committed after the caller looked at the role
// leaves no token with a grant the role no longer holds.
func TestAMintAfterAChangeOfRoleIsHeldToTheRoleItIsNow(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	other, err := tw.a.svc.AddBareMemberForTest(asOperator(t), tw.org, access.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	holder := access.TokenHolder{Kind: access.HolderMember, ID: other}
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := tw.a.svc.ChangeRole(ctx, tx, tw.scope, other, access.RoleViewer)
		return err
	})
	// The caller read the role before the change: it asks for the grant of an Owner.
	if _, err := tw.tryMint(t, tw.a, holder, access.RoleOwner, access.PersonalLife); !errors.Is(err, access.ErrTokenRole) {
		t.Errorf("an owner's grant for a member who is a viewer now: %v", err)
	}
	if _, err := tw.tryMint(t, tw.a, holder, access.RoleViewer, access.PersonalLife); err != nil {
		t.Errorf("a viewer's grant for a viewer: %v", err)
	}
	// A service account's grant is held to its role as well.
	if _, err := tw.tryMint(t, tw.a, tw.service, "maintainer", access.ServiceLife); !errors.Is(err, access.ErrTokenRole) {
		t.Errorf("a maintainer's grant for a developer account: %v", err)
	}
}

// A change of role ends a member's tokens when the new role holds less than the old one, and records why; one that holds more ends
// none, since a token's use is its grant within the role as it is.
func TestAChangeOfRoleEndsTokensOnlyWhenTheNewRoleHoldsLess(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	demoted, err := tw.a.svc.AddBareMemberForTest(asOperator(t), tw.org, access.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	promoted, err := tw.a.svc.AddBareMemberForTest(asOperator(t), tw.org, access.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	down := access.TokenHolder{Kind: access.HolderMember, ID: demoted}
	up := access.TokenHolder{Kind: access.HolderMember, ID: promoted}
	tw.mint(t, tw.a, down, "viewer", access.PersonalLife)
	tw.mint(t, tw.a, up, "viewer", access.PersonalLife)
	for member, role := range map[uuid.UUID]string{demoted: access.RoleViewer, promoted: access.RoleOwner} {
		write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := tw.a.svc.ChangeRole(ctx, tx, tw.scope, member, role)
			return err
		})
	}
	if got := tw.tokensOf(t, down); len(got) != 1 || got[0].RevokedAt == nil || got[0].RevokeReason != access.RevokedRoleChanged {
		t.Errorf("the token of a member who was demoted: %+v", got)
	}
	if got := tw.tokensOf(t, up); len(got) != 1 || got[0].RevokedAt != nil {
		t.Errorf("the token of a member who was promoted: %+v", got)
	}
	if n := tw.w.ledgerKinds(tw.scope)[access.KindTokenRevoked]; n != 1 {
		t.Errorf("%d revocations recorded", n)
	}
}

// Ending a holder's tokens leaves the ones that expired alone: they get no entry in the ledger and their state in a list does not
// become revoked.
func TestEndingAHoldersTokensLeavesExpiredOnesAlone(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	day := 24 * time.Hour
	short := tw.mint(t, tw.a, tw.service, "viewer", day)
	long := tw.mint(t, tw.a, tw.service, "viewer", access.ServiceLife)
	tw.w.clk.Advance(2 * day)
	var ended int64
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		ended, err = tw.a.svc.DisableServiceAccount(ctx, tx, tw.scope, tw.service.ID)
		return err
	})
	if ended != 1 || tw.w.ledgerKinds(tw.scope)[access.KindTokenRevoked] != 1 {
		t.Errorf("%d tokens ended, %d revocations recorded", ended, tw.w.ledgerKinds(tw.scope)[access.KindTokenRevoked])
	}
	for _, info := range tw.tokensOf(t, tw.service) {
		if (info.ID == short.ID) != (info.RevokedAt == nil) || info.ID == long.ID && info.RevokedAt == nil {
			t.Errorf("the token %v: revoked at %v", info.ID, info.RevokedAt)
		}
	}
}

// A holder has at most MaxLiveTokens live tokens: the next is refused, a revoked token or an expired one frees a place, and the count
// is of the holder's own.
func TestAHolderHasAtMostOneHundredLiveTokens(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	day := 24 * time.Hour
	if err := tw.mintMany(t, tw.service, access.MaxLiveTokens-1, day); err != nil {
		t.Fatal(err)
	}
	last := tw.mint(t, tw.a, tw.service, "viewer", access.ServiceLife)
	if _, err := tw.tryMint(t, tw.a, tw.service, "viewer", access.ServiceLife); !errors.Is(err, access.ErrTokenLimit) {
		t.Fatalf("the 101st live token: %v", err)
	}
	if _, err := tw.tryMint(t, tw.a, tw.agent, "reporter", access.AgentLife); err != nil {
		t.Errorf("another holder's first token: %v", err)
	}
	tw.revoke(t, tw.a, last.ID)
	if _, err := tw.tryMint(t, tw.a, tw.service, "viewer", access.ServiceLife); err != nil {
		t.Errorf("a token after one was revoked: %v", err)
	}
	if _, err := tw.tryMint(t, tw.a, tw.service, "viewer", access.ServiceLife); !errors.Is(err, access.ErrTokenLimit) {
		t.Fatalf("the 101st live token again: %v", err)
	}
	tw.w.clk.Advance(2 * day)
	if _, err := tw.tryMint(t, tw.a, tw.service, "viewer", access.ServiceLife); err != nil {
		t.Errorf("a token once the short ones expired: %v", err)
	}
}

// An Organization has at most MaxActiveServiceAccounts active service accounts: the next is refused, a disabled one frees a place.
func TestAnOrganizationHasAtMostAThousandActiveServiceAccounts(t *testing.T) {
	tw := newTokenWorld(t, "acme") // it has two already
	create := func(n int, name string) error {
		return wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			for i := range n {
				if _, err := tw.a.svc.CreateServiceAccount(ctx, tx, tw.scope, access.AccountService, fmt.Sprintf("%s%d", name, i), "viewer"); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if err := create(access.MaxActiveServiceAccounts-2-1, "bulk"); err != nil {
		t.Fatal(err)
	}
	if err := create(1, "last"); err != nil {
		t.Fatalf("the 1,000th account: %v", err)
	}
	if err := create(1, "over"); !errors.Is(err, access.ErrAccountLimit) {
		t.Fatalf("the 1,001st account: %v", err)
	}
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := tw.a.svc.DisableServiceAccount(ctx, tx, tw.scope, tw.service.ID)
		return err
	})
	if err := create(1, "after"); err != nil {
		t.Errorf("an account after one was disabled: %v", err)
	}
}

// Two mints for one holder that has 99 live tokens run one after the other: the second waits for the first's lock on the holder, then
// counts the first's token and is refused, so the holder ends with exactly 100.
func TestTwoMintsAtOnceAtNinetyNineLeaveExactlyOneHundred(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	if err := tw.mintMany(t, tw.service, access.MaxLiveTokens-1, access.ServiceLife); err != nil {
		t.Fatal(err)
	}
	made, release := make(chan struct{}), make(chan struct{})
	free := sync.OnceFunc(func() { close(release) })
	defer free()
	mint := func(hold bool) error {
		return wall.InOrg(asMemberOf(t), tw.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := tw.a.svc.MintToken(ctx, tx, tw.scope, access.NewToken{Holder: tw.service, Name: "race", Role: "viewer", Life: access.ServiceLife, CreatedByKind: access.MadeByMember, CreatedBy: tw.member.ID})
			if err == nil && hold {
				close(made)
				<-release
			}
			return err
		})
	}
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { first <- mint(true) }()
	<-made
	go func() { second <- mint(false) }()
	watch := testlib.Watch(t, tw.w.url)
	for !watch.LockWaiting(t.Context()) {
		select {
		case err := <-second:
			t.Fatalf("the second mint did not wait for the first: %v", err)
		default:
		}
		runtime.Gosched()
	}
	free()
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := <-second; !errors.Is(err, access.ErrTokenLimit) {
		t.Errorf("the second mint: %v", err)
	}
	live := 0
	for _, info := range tw.tokensOf(t, tw.service) {
		if info.RevokedAt == nil {
			live++
		}
	}
	if live != access.MaxLiveTokens {
		t.Errorf("%d live tokens, want %d", live, access.MaxLiveTokens)
	}
}
