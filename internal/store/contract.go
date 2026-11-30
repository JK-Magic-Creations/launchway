package store

import (
	"context"
	"database/sql"
	"errors"
)

// ContractKeys is the one-way step that turns on several Bases for the
// identity tables: their keys, which began with the name alone (a username,
// a token's hash), begin with base_id instead, and base_id loses its
// default, so that a statement that forgets it fails instead of landing in the
// default Base.
//
// Migration 52 did not do this, on purpose: it only added base_id beside
// the old keys, so that an installation with one Base keeps every ability it
// had, including going back to the previous build. This step cannot be
// undone except from a backup; it records itself (meta wall_keys) and raises
// the lowest schema a build may run against to minSchema. It is safe to call
// again and from several servers at once.
func (e *Env) ContractKeys(_ context.Context, minSchema int) error {
	return e.contractTables("wall_keys", LockContractIdentity, contractIdentityTables, "contractIdentityTables", minSchema)
}

// KeysAreComposite says whether ContractKeys has run.
func (e *Env) KeysAreComposite() (bool, error) {
	var v string
	err := e.DB.QueryRow(`SELECT value FROM meta WHERE key = 'wall_keys'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "composite", err
}

// contractIdentityTables are the tables ContractKeys rebuilds (by rebuild.rebuild, as the others are).
var contractIdentityTables = []rebuild{
	{name: "users", key: "username", columns: []string{
		"username TEXT NOT NULL",
		"group_list TEXT NOT NULL",
		"last_login {{BIG}} NOT NULL",
		"display_name TEXT NOT NULL DEFAULT ''",
		"email TEXT NOT NULL DEFAULT ''",
		"email_verified INTEGER NOT NULL DEFAULT 0",
	}},
	{name: "sessions", key: "id_hash", columns: []string{
		"id_hash TEXT NOT NULL",
		"username TEXT NOT NULL",
		"created_at {{BIG}} NOT NULL",
		"last_seen {{BIG}} NOT NULL",
		"expires_at {{BIG}} NOT NULL",
		"source TEXT NOT NULL DEFAULT ''",
	},
		indexes: []string{
			`CREATE INDEX sessions_expires ON sessions(expires_at)`,
			`CREATE INDEX sessions_base_user ON sessions(base_id, username)`,
		}},
	{name: "api_tokens", key: "id", columns: []string{
		"id TEXT NOT NULL",
		"hash TEXT NOT NULL",
		"username TEXT NOT NULL",
		"name TEXT NOT NULL",
		"created_at {{BIG}} NOT NULL",
		"expires_at {{BIG}} NOT NULL",
		"last_used {{BIG}} NOT NULL DEFAULT 0",
		"role TEXT NOT NULL DEFAULT ''",
		"projects TEXT NOT NULL DEFAULT ''",
		"last_used_from TEXT NOT NULL DEFAULT ''",
		"repos TEXT NOT NULL DEFAULT ''",
		"repo_access TEXT NOT NULL DEFAULT ''",
		"source_ranges TEXT NOT NULL DEFAULT ''",
		"source TEXT NOT NULL DEFAULT ''",
		"minted_by TEXT NOT NULL DEFAULT ''",
	},
		constraints: []string{"UNIQUE (base_id, hash)", "UNIQUE (base_id, username, name)"}},
	{name: "local_accounts", key: "username", columns: []string{
		"username TEXT NOT NULL",
		"display_name TEXT NOT NULL DEFAULT ''",
		"email TEXT NOT NULL DEFAULT ''",
		"role TEXT NOT NULL",
		"password_hash TEXT NOT NULL DEFAULT ''",
		"password_set_at {{BIG}} NOT NULL DEFAULT 0",
		"totp_secret TEXT NOT NULL DEFAULT ''",
		"totp_confirmed INTEGER NOT NULL DEFAULT 0",
		"totp_last_step {{BIG}} NOT NULL DEFAULT 0",
		"failed_count {{BIG}} NOT NULL DEFAULT 0",
		"locked_until {{BIG}} NOT NULL DEFAULT 0",
		"disabled INTEGER NOT NULL DEFAULT 0",
		"break_glass INTEGER NOT NULL DEFAULT 0",
		"created_at {{BIG}} NOT NULL",
		"created_by TEXT NOT NULL DEFAULT ''",
		"last_login_at {{BIG}} NOT NULL DEFAULT 0",
	}},
	{name: "local_links", key: "token_hash", columns: []string{
		"token_hash TEXT NOT NULL",
		"username TEXT NOT NULL",
		"kind TEXT NOT NULL",
		"role TEXT NOT NULL DEFAULT ''",
		"created_at {{BIG}} NOT NULL",
		"created_by TEXT NOT NULL DEFAULT ''",
		"expires_at {{BIG}} NOT NULL",
		"used_at {{BIG}} NOT NULL DEFAULT 0",
	},
		indexes: []string{
			`CREATE INDEX local_links_user ON local_links(base_id, username)`,
		}},
	{name: "local_recovery_codes", key: "username, code_hash", columns: []string{
		"username TEXT NOT NULL",
		"code_hash TEXT NOT NULL",
		"used_at {{BIG}} NOT NULL DEFAULT 0",
	}},
}
