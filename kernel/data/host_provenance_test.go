package data_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// The statements of the tests of host provenance: a token or a member the host made, as the owner login makes it, and what the
// application's login may then do to it.
const (
	makeHostToken = `INSERT INTO kernel.tokens (org_id, id, holder_kind, holder_id, scheme, name, role, verifier_sealed, expires_at, created_by_kind)
VALUES ($1, $2, 'member', $3, 'lwp', 'host', 'owner', $4, now() + interval '1 day', 'host')`
	makeMemberToken = `INSERT INTO kernel.tokens (org_id, id, holder_kind, holder_id, scheme, name, role, verifier_sealed, expires_at, created_by_kind, created_by)
VALUES ($1, $2, 'member', $3, 'lwp', 'own', 'owner', $4, now() + interval '1 day', 'member', $3)`
	makeMember     = `INSERT INTO kernel.members (org_id, id, role, origin) VALUES ($1, $2, 'owner', $3)`
	makePerson     = `INSERT INTO kernel.people (id, handle_sealed) VALUES ($1, $2)`
	makeMembership = `INSERT INTO kernel.memberships (person_id, organization_id, member_id) VALUES ($1, $2, $3)`
)

// refused says the database refused the statement for the login it came from (insufficient_privilege), whatever else it is.
func refused(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "42501"
}

// inOrg runs one statement in a transaction bound to the Organization and committed, and returns its error.
func statementIn(t *testing.T, pool *pgxpool.Pool, org uuid.UUID, sql string, args ...any) error {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(t, tx)
	must(t, tx, bindChecked, data.OrgSetting, org.String(), data.UnitSetting, unitOff, data.UnitKeptSetting, noBookkeeping)
	if _, err = tx.Exec(t.Context(), sql, args...); err != nil {
		return err
	}
	return tx.Commit(t.Context())
}

func envelope() []byte {
	b := make([]byte, 62)
	b[0] = 1
	return b
}

// A token or a member the host made, and a link of a person to such a member, is accepted from the owner login alone; the
// application's login may only revoke such a token (the revocation columns, once), and may change nothing else of it, nor of such a
// member. What it does to a token or a member it made itself is not touched. This is host provenance: it does not stop a login that
// is already inside the walls from doing what the walls allow, only from making or changing what says the host did it.
func TestTheDatabaseKeepsHostProvenanceToTheOwnerLogin(t *testing.T) {
	appURL := testlib.DatabaseURL(t, fixture.Source())
	app, owner := pgPoolOf(t, appURL), pgPoolOf(t, testlib.OwnerURL(t, appURL))
	org := newID(t)
	exec(t, app, makeOrgIn, org.String())
	hostToken, ownToken, holder, hostMember, ownMember := newID(t), newID(t), newID(t), newID(t), newID(t)
	people := []uuid.UUID{newID(t), newID(t), newID(t)}
	if err := statementIn(t, app, org, makeHostToken, org, newID(t), holder, envelope()); !refused(err) {
		t.Errorf("the application login made a token of the host: %v", err)
	}
	if err := statementIn(t, app, org, makeMember, org, hostMember, "host"); !refused(err) {
		t.Errorf("the application login made a member of the host: %v", err)
	}
	for _, c := range []struct {
		sql  string
		args []any
	}{
		{makeHostToken, []any{org, hostToken, holder, envelope()}},
		{makeMemberToken, []any{org, ownToken, holder, envelope()}},
		{makeMember, []any{org, hostMember, "host"}},
		{makeMember, []any{org, ownMember, "first_owner"}},
		{makePerson, []any{people[0], envelope()}},
		{makePerson, []any{people[1], envelope()}},
		{makePerson, []any{people[2], envelope()}},
	} {
		if err := statementIn(t, owner, org, c.sql, c.args...); err != nil {
			t.Fatalf("the owner login: %v", err)
		}
	}
	if err := statementIn(t, app, org, makeMembership, people[0], org, hostMember); !refused(err) {
		t.Errorf("the application login linked a person to a member of the host: %v", err)
	}
	for name, sql := range map[string]string{
		"the verifier": `UPDATE kernel.tokens SET verifier_sealed = set_byte($3, 61, 7) WHERE org_id = $1 AND id = $2`,
		"the expiry":   `UPDATE kernel.tokens SET expires_at = expires_at + interval '1 hour' WHERE org_id = $1 AND id = $2 AND $3::bytea IS NOT NULL`,
		"the role":     `UPDATE kernel.tokens SET role = 'viewer' WHERE org_id = $1 AND id = $2 AND $3::bytea IS NOT NULL`,
		"the holder":   `UPDATE kernel.tokens SET holder_id = gen_random_uuid() WHERE org_id = $1 AND id = $2 AND $3::bytea IS NOT NULL`,
		"the maker":    `UPDATE kernel.tokens SET created_by_kind = 'member', created_by = holder_id WHERE org_id = $1 AND id = $2 AND $3::bytea IS NOT NULL`,
	} {
		if err := statementIn(t, app, org, sql, org, hostToken, envelope()); !refused(err) {
			t.Errorf("the application login changed %s of a token of the host: %v", name, err)
		}
	}
	if err := statementIn(t, app, org, `UPDATE kernel.members SET role = 'viewer' WHERE org_id = $1 AND id = $2`, org, hostMember); !refused(err) {
		t.Errorf("the application login changed the role of a member of the host: %v", err)
	}
	if err := statementIn(t, app, org, `UPDATE kernel.tokens SET verifier_sealed = set_byte($3, 61, 7) WHERE org_id = $1 AND id = $2`, org, ownToken, envelope()); err != nil {
		t.Errorf("the application login changed a token a member made: %v", err)
	}
	if err := statementIn(t, app, org, makeMembership, people[1], org, ownMember); err != nil {
		t.Errorf("the application login linked a person to a member that is not the host's: %v", err)
	}
	const revoke = `UPDATE kernel.tokens SET revoked_at = now(), revoke_reason = 'revoked' WHERE org_id = $1 AND id = $2`
	if err := statementIn(t, app, org, revoke, org, hostToken); err != nil {
		t.Errorf("the application login revoked a token of the host: %v", err)
	}
	if err := statementIn(t, app, org, `UPDATE kernel.tokens SET revoked_at = NULL, revoke_reason = NULL WHERE org_id = $1 AND id = $2`, org, hostToken); !refused(err) {
		t.Errorf("the application login made a revoked token of the host live again: %v", err)
	}
	if err := statementIn(t, owner, org, `UPDATE kernel.members SET role = 'viewer' WHERE org_id = $1 AND id = $2`, org, hostMember); err != nil {
		t.Errorf("the owner login changed a member of the host: %v", err)
	}
	if err := statementIn(t, owner, org, makeMembership, people[2], org, hostMember); err != nil {
		t.Errorf("the owner login linked a person to a member of the host: %v", err)
	}
}

// The same, for what the first test leaves: a member token made into a token of the host and a host member made into another origin,
// a link changed to a member of the host or to another person, a link made while the transaction is bound to another Organization
// (where the member is not visible), the removal of each of them, and the removal and making again of the same id; and the erasure of
// an Organization that is being deleted still removes them all (the participants of the erasure run on the application login).
func TestTheDatabaseKeepsHostProvenanceOnTheEdgesAndRemovals(t *testing.T) {
	appURL := testlib.DatabaseURL(t, fixture.Source())
	app, owner := pgPoolOf(t, appURL), pgPoolOf(t, testlib.OwnerURL(t, appURL))
	org, other := newID(t), newID(t)
	exec(t, app, makeOrgIn, org.String())
	exec(t, app, makeOrgIn, other.String())
	hostToken, ownToken, holder, hostMember, ownMember := newID(t), newID(t), newID(t), newID(t), newID(t)
	people := []uuid.UUID{newID(t), newID(t), newID(t)}
	for _, c := range []struct {
		sql  string
		args []any
	}{
		{makeHostToken, []any{org, hostToken, holder, envelope()}},
		{makeMemberToken, []any{org, ownToken, holder, envelope()}},
		{makeMember, []any{org, hostMember, "host"}},
		{makeMember, []any{org, ownMember, "first_owner"}},
		{makePerson, []any{people[0], envelope()}},
		{makePerson, []any{people[1], envelope()}},
		{makePerson, []any{people[2], envelope()}},
		{makeMembership, []any{people[0], org, hostMember}},
		{makeMembership, []any{people[1], org, ownMember}},
	} {
		if err := statementIn(t, owner, org, c.sql, c.args...); err != nil {
			t.Fatalf("the owner login: %v", err)
		}
	}
	for name, c := range map[string]struct {
		in  uuid.UUID
		sql string
		arg []any
	}{
		"a member's token made into one of the host's": {org, `UPDATE kernel.tokens SET created_by_kind = 'host', created_by = NULL WHERE org_id = $1 AND id = $2`, []any{org, ownToken}},
		"a host member made into another origin":       {org, `UPDATE kernel.members SET origin = 'first_owner' WHERE org_id = $1 AND id = $2`, []any{org, hostMember}},
		"a link changed to the member of the host":     {org, `UPDATE kernel.memberships SET member_id = $3 WHERE organization_id = $1 AND person_id = $2`, []any{org, people[1], hostMember}},
		"the person of a link of the host changed":     {org, `UPDATE kernel.memberships SET person_id = $3 WHERE organization_id = $1 AND person_id = $2`, []any{org, people[0], people[2]}},
		"a link made while bound to another":           {other, makeMembership, []any{people[2], org, hostMember}},
		"a link to a member that does not exist":       {org, makeMembership, []any{people[2], org, newID(t)}},
		"a token of the host removed":                  {org, `DELETE FROM kernel.tokens WHERE org_id = $1 AND id = $2`, []any{org, hostToken}},
		"a member of the host removed":                 {org, `DELETE FROM kernel.members WHERE org_id = $1 AND id = $2`, []any{org, hostMember}},
		"a link of a member of the host removed":       {org, `DELETE FROM kernel.memberships WHERE organization_id = $1 AND member_id = $2`, []any{org, hostMember}},
	} {
		if err := statementIn(t, app, c.in, c.sql, c.arg...); !refused(err) {
			t.Errorf("the application login: %s: %v", name, err)
		}
	}
	if err := statementIn(t, app, org, `DELETE FROM kernel.tokens WHERE org_id = $1 AND id = $2`, org, ownToken); err != nil {
		t.Errorf("the application login removed a token a member made: %v", err)
	}
	if err := statementIn(t, app, org, makeHostToken, org, hostToken, holder, envelope()); !refused(err) {
		t.Errorf("the application login made the token of the host again under its id: %v", err)
	}
	exec(t, app, stepOrgTo, org.String(), "suspended")
	exec(t, app, stepOrgTo, org.String(), "deleting")
	for _, sql := range []string{
		`DELETE FROM kernel.tokens WHERE org_id = $1`, `DELETE FROM kernel.memberships WHERE organization_id = $1`, `DELETE FROM kernel.members WHERE org_id = $1`,
	} {
		if err := statementIn(t, app, org, sql, org); err != nil {
			t.Errorf("the erasure of a deleting Organization: %s: %v", sql, err)
		}
	}
}
