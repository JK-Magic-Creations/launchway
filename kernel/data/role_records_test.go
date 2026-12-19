package data_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// Enrollment is installation-wide. Pin the stored fields as well as the absence of a wall: a raw code, private key or independently
// writable fingerprint has no column here.
func TestRoleEnrollmentTablesAreInstallationRecords(t *testing.T) {
	pool := pgPoolOf(t, testlib.DatabaseURL(t))
	for table, columns := range map[string][]string{
		"kernel.role_servers": {"id", "role", "name", "run_by", "owner_org_id", "state", "grant_version", "version", "created_at", "updated_at", "revoked_at", "revoke_reason"},
		"kernel.role_replicas": {"id", "server_id", "public_key", "key_version", "key_expires_at", "state", "versions", "version", "created_at", "updated_at",
			"confirmed_at", "confirmed_by_kind", "confirmed_by", "revoked_at", "revoke_reason", "previous_public_key", "previous_key_version", "previous_key_used_at", "rotated_at"},
		"kernel.role_seen":         {"replica_id", "seen_at"},
		"kernel.role_old_key_uses": {"replica_id", "key_version", "uses", "last_used_at"},
		"kernel.role_join_codes":   {"id", "server_id", "verifier_sealed", "uses", "uses_left", "created_at", "expires_at", "voided_at", "issued_by_kind", "issued_by"},
	} {
		var walled bool
		var got []string
		err := pool.QueryRow(t.Context(), `SELECT relrowsecurity OR relforcerowsecurity,
			ARRAY(SELECT attname::text FROM pg_attribute WHERE attrelid = c.oid AND attnum > 0 AND NOT attisdropped ORDER BY attnum)
			FROM pg_class c WHERE c.oid = $1::regclass`, table).Scan(&walled, &got)
		if err != nil || walled || !slices.Equal(got, columns) {
			t.Errorf("%s: walled=%v, columns=%v, error=%v; want unwalled with %v", table, walled, got, err, columns)
		}
	}
}

// The owner of a customer-run server is a plain id with no foreign key: an Organization's row is never removed (deleted is a state of
// it), and a record that no row of the table of Organizations holds a reference to cannot be taken away or blocked by one.
func TestAServerRecordHoldsNoReferenceToItsOrganization(t *testing.T) {
	pool := pgPoolOf(t, testlib.DatabaseURL(t))
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_constraint WHERE conrelid = 'kernel.role_servers'::regclass AND contype = 'f'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the server record has %d foreign keys, %v", n, err)
	}
	exec(t, pool, `INSERT INTO kernel.role_servers (id, role, name, run_by, owner_org_id) VALUES ($1, 'devices', 'east', 'customer', $2)`, newID(t), newID(t))
}

func TestRoleEnrollmentRecordConstraints(t *testing.T) {
	pool := pgPoolOf(t, testlib.DatabaseURL(t))
	server, replica, code, org := newID(t), newID(t), newID(t), newID(t)
	const serverSQL = `INSERT INTO kernel.role_servers (id, role, name, run_by, owner_org_id) VALUES ($1, 'devices', $2, $3, $4)`
	exec(t, pool, serverSQL, newID(t), "east", "customer", org)
	exec(t, pool, serverSQL, server, "east", "platform", nil)
	const replicaSQL = `INSERT INTO kernel.role_replicas (id, server_id, public_key, key_expires_at, versions) VALUES ($1, $2, $3, now() + interval '1 day', $4)`
	good := []string{"core 1.0", "devices 1.2"}
	exec(t, pool, replicaSQL, replica, server, make([]byte, 32), good)
	const codeSQL = `INSERT INTO kernel.role_join_codes (id, server_id, verifier_sealed, uses, uses_left, expires_at, issued_by_kind, issued_by)
		VALUES ($1, $2, $3, $4, $4, now() + interval '1 hour', $5, $6)`
	envelope := make([]byte, 62)
	envelope[0] = 1
	exec(t, pool, codeSQL, code, server, envelope, 1, "operator", newID(t))
	var pending bool
	err := pool.QueryRow(t.Context(), `SELECT s.state = 'pending' AND s.grant_version = 1 AND s.version = 1 AND r.state = 'pending' AND r.key_version = 1 AND r.version = 1 AND c.uses_left = 1
		FROM kernel.role_servers s JOIN kernel.role_replicas r ON r.server_id = s.id JOIN kernel.role_join_codes c ON c.server_id = s.id
		WHERE s.id = $1`, server).Scan(&pending)
	if err != nil || !pending {
		t.Fatalf("new enrollment defaults: %v, %v", pending, err)
	}
	someone := uuid.New()
	for _, c := range []struct {
		constraint, sql string
		args            []any
	}{
		{"role_servers_owner_check", serverSQL, []any{newID(t), "west", "customer", nil}},
		{"role_servers_owner_check", serverSQL, []any{newID(t), "west", "platform", org}},
		{"role_servers_name_check", serverSQL, []any{newID(t), "West", "platform", nil}},
		{"role_servers_role_owner_name_key", serverSQL, []any{newID(t), "east", "platform", nil}},
		{"role_servers_state_check", `UPDATE kernel.role_servers SET state = 'unreachable' WHERE id = $1`, []any{server}},
		{"role_servers_grant_version_check", `UPDATE kernel.role_servers SET grant_version = 0 WHERE id = $1`, []any{server}},
		{"role_servers_version_check", `UPDATE kernel.role_servers SET version = 0 WHERE id = $1`, []any{server}},
		{"role_servers_revoked_check", `UPDATE kernel.role_servers SET state = 'revoked' WHERE id = $1`, []any{server}},
		{"role_servers_revoked_check", `UPDATE kernel.role_servers SET revoked_at = now(), revoke_reason = 'revoked' WHERE id = $1`, []any{server}},
		{"role_replicas_public_key_check", replicaSQL, []any{newID(t), server, make([]byte, 64), good}},
		{"role_replicas_public_key_key", replicaSQL, []any{newID(t), server, make([]byte, 32), good}},
		{"role_replicas_versions_check", replicaSQL, []any{newID(t), server, bytes32(1), []string{}}},
		{"role_replicas_versions_check", replicaSQL, []any{newID(t), server, bytes32(2), []string{"core 1"}}},
		{"role_replicas_versions_check", replicaSQL, []any{newID(t), server, bytes32(3), []string{"core 1.0", "a 1.0", "b 1.0", "c 1.0", "d 1.0", "e 1.0", "f 1.0", "g 1.0", "h 1.0"}}},
		{"role_replicas_key_version_check", `UPDATE kernel.role_replicas SET key_version = 0 WHERE id = $1`, []any{replica}},
		{"role_replicas_state_check", `UPDATE kernel.role_replicas SET state = 'ready' WHERE id = $1`, []any{replica}},
		{"role_replicas_state_confirmed_check", `UPDATE kernel.role_replicas SET state = 'active' WHERE id = $1`, []any{replica}},
		{"role_replicas_confirmed_check", `UPDATE kernel.role_replicas SET confirmed_at = now() WHERE id = $1`, []any{replica}},
		{"role_replicas_confirmed_by_kind_check", `UPDATE kernel.role_replicas SET confirmed_at = now(), confirmed_by_kind = 'robot', confirmed_by = $2 WHERE id = $1`, []any{replica, someone}},
		{"role_replicas_previous_key_check", `UPDATE kernel.role_replicas SET previous_public_key = $2, previous_key_version = 1 WHERE id = $1`, []any{replica, []byte("short")}},
		{"role_replicas_previous_key_check", `UPDATE kernel.role_replicas SET previous_public_key = $2 WHERE id = $1`, []any{replica, bytes32(7)}},
		{"role_replicas_previous_key_check", `UPDATE kernel.role_replicas SET previous_key_used_at = now() WHERE id = $1`, []any{replica}},
		{"role_replicas_previous_key_check", `UPDATE kernel.role_replicas SET previous_public_key = $2, previous_key_version = 1 WHERE id = $1`, []any{replica, bytes32(7)}},
		{"role_replicas_previous_key_check", `UPDATE kernel.role_replicas SET rotated_at = now() WHERE id = $1`, []any{replica}},
		{"role_old_key_uses_check", `INSERT INTO kernel.role_old_key_uses (replica_id, key_version, uses, last_used_at) VALUES ($1, 0, 1, now())`, []any{replica}},
		{"role_old_key_uses_check", `INSERT INTO kernel.role_old_key_uses (replica_id, key_version, uses, last_used_at) VALUES ($1, 1, 0, now())`, []any{replica}},
		{"role_old_key_uses_replica_id_fkey", `INSERT INTO kernel.role_old_key_uses (replica_id, key_version, uses, last_used_at) VALUES ($1, 1, 1, now())`, []any{newID(t)}},
		{"role_replicas_revoked_check", `UPDATE kernel.role_replicas SET state = 'revoked' WHERE id = $1`, []any{replica}},
		{"role_replicas_revoked_check", `UPDATE kernel.role_replicas SET state = 'revoked', revoked_at = now(), revoke_reason = 'tired' WHERE id = $1`, []any{replica}},
		{"role_join_codes_server_id_fkey", codeSQL, []any{newID(t), newID(t), envelope, 1, "operator", someone}},
		{"role_join_codes_verifier_sealed_check", codeSQL, []any{newID(t), server, []byte("not-a-verifier"), 1, "operator", someone}},
		{"role_join_codes_uses_check", codeSQL, []any{newID(t), server, envelope, 0, "operator", someone}},
		{"role_join_codes_issued_by_kind_check", codeSQL, []any{newID(t), server, envelope, 1, "robot", someone}},
		{"role_join_codes_expires_at_check", `UPDATE kernel.role_join_codes SET expires_at = created_at WHERE id = $1`, []any{code}},
		{"role_join_codes_expires_at_check", `UPDATE kernel.role_join_codes SET expires_at = created_at + interval '8 days' WHERE id = $1`, []any{code}},
		{"role_join_codes_uses_left_check", `UPDATE kernel.role_join_codes SET uses_left = -1 WHERE id = $1`, []any{code}},
		{"role_join_codes_uses_left_check", `UPDATE kernel.role_join_codes SET uses_left = 2 WHERE id = $1`, []any{code}},
	} {
		_, err := pool.Exec(t.Context(), c.sql, c.args...)
		if _, got, ok := data.Violation(err); !ok || got != c.constraint {
			t.Errorf("want %s refusal, got %v", c.constraint, err)
		}
	}
	exec(t, pool, `UPDATE kernel.role_servers SET state = 'revoked', revoked_at = now(), revoke_reason = 'revoked' WHERE id = $1`, server)
	exec(t, pool, serverSQL, newID(t), "east", "platform", nil) // the name of a revoked server is free again
}

func bytes32(b byte) []byte {
	out := make([]byte, 32)
	out[0] = b
	return out
}
