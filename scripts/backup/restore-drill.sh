#!/bin/sh
# The restore drill: proves the newest set can be restored, by restoring it into a throwaway PostgreSQL server that this script
# starts and removes itself (no production database, and no network, is touched), and checking what came back. A backup nobody has
# restored is a hope; this is the weekly proof.
#
# It checks, in order: the newest set is not stale; its files are the ones the passphrase authenticated; it says it is complete; the
# dump decrypts to the bytes the backup recorded; the restore runs clean in one transaction; the restored database has as many
# tables as the dump lists, as many applied migrations as the manifest says, and the settings a dump does not carry; every object of
# the set's blob index is in the copy with its size and SHA-256; every object the restored database calls live is in that index; and
# every Git bundle of the set unpacks, holds the refs the set lists, and no repository of the restored database is left out.
#
#   restore-drill.sh [SETDIR]       the newest daily set, unless one is named
#
# The scratch server needs about the size of the database in free space under TMPDIR (default /tmp). Exit codes: 0 the drill
# passed; 1 it failed (the report says which check); 2 not set up right. The result is also written to BACKUP_DRILL_RECORD (default BACKUP_DIR/drill).
# shellcheck source-path=SCRIPTDIR source=lib.sh
. "$(dirname "$0")/lib.sh"

require_settings
need initdb pg_ctl pg_restore psql
set_dir=${1:-$(newest_set)}
# The drill only reads the volume of the sets, so it can be given that volume read-only: its record is written elsewhere.
record=${BACKUP_DRILL_RECORD:-$BACKUP_DIR/drill}
started=$(date -u +%Y-%m-%dT%H:%M:%SZ)

result() {
	printf 'result=%s\nchecked_at=%s\nset=%s\nreason=%s\n' "$1" "$started" "$(basename "${set_dir:-none}")" "$2" > "$record.new"
	mv "$record.new" "$record"
}
fail() {
	result failed "$1"
	die "$1" 1
}

[ -n "$set_dir" ] && [ -f "$set_dir/manifest.json" ] || fail "there is no finished set to restore"

cutoff=$(date -u -d "@$(($(date +%s) - max_age_hours * 3600))" +%Y%m%dT%H%M%SZ)
stamp=$(basename "$set_dir")
latest=$(date -u -d "@$(($(date +%s) + 3600))" +%Y%m%dT%H%M%SZ)
[ "$(printf '%s' "$stamp" | tr -d TZ)" -le "$(printf '%s' "$latest" | tr -d TZ)" ] || fail "the newest set is named $stamp, which is more than an hour in the future: the clock of the backup job is wrong"
[ "$(printf '%s' "$stamp" | tr -d TZ)" -gt "$(printf '%s' "$cutoff" | tr -d TZ)" ] || fail "the newest set is $stamp, older than $max_age_hours hours: the nightly backup is not running"
check_set_files "$set_dir" || fail "the set's files do not match its checksums, or the checksums are not the ones the passphrase made"
# The age above is read from the name, so the name must be the one the authenticated manifest records.
made=$(json_get "$set_dir/manifest.json" stamp)
[ "$made" = "$stamp" ] || fail "the set is named $stamp and its manifest says $made: its age cannot be told from its name"
[ "$(json_get "$set_dir/manifest.json" complete)" = true ] || fail "the set $stamp says it is incomplete"

scratch=$(mktemp -d -t drill.XXXXXX)
stop() {
	if [ -f "$scratch/data/postmaster.pid" ]; then
		pg_ctl --pgdata "$scratch/data" --mode immediate stop > /dev/null 2>&1 || say "the scratch server did not stop cleanly; its directory is removed anyway"
	fi
	rm -rf "${scratch:?}"
}
trap stop EXIT

decrc="$scratch/decrypt.rc"
plain=$(
	{
		decrypt "$set_dir/db.dump.enc" || echo "$?" > "$decrc"
	} | sha256sum | awk '{ print $1 }'
)
[ ! -s "$decrc" ] || fail "the dump cannot be decrypted"
[ "$plain" = "$(json_get "$set_dir/manifest.json" plain_sha256)" ] || fail "the dump decrypts to other bytes than the backup recorded"

mkdir -p "$scratch/sock"
initdb --pgdata "$scratch/data" --username drill --auth trust --no-sync --encoding=UTF8 > /dev/null || fail "the scratch server could not be made"
pg_ctl --pgdata "$scratch/data" --wait --log "$scratch/log" -o "-c listen_addresses= -c unix_socket_directories=$scratch/sock -c fsync=off -c max_connections=20" start > /dev/null || fail "the scratch server did not start"

# Everything below talks to the scratch server only: the production login never reaches this script.
unset PGPASSFILE PGSERVICE PGSERVICEFILE PGPASSWORD PGPORT PGSSLMODE
export PGHOST="$scratch/sock" PGUSER=drill PGDATABASE=drill
PGDATABASE=postgres sql 'create database drill' || fail "the scratch database could not be made"

# Only the scripts' own words go into the report: PostgreSQL's errors can quote rows.
sh "$(dirname "$0")/restore.sh" "$set_dir" > "$scratch/restore.log" 2>&1 || fail "the restore failed: $(sed -n 's/^[^ ]* FAILED: //p' "$scratch/restore.log" | tr '\n' ' ')"

# A partition is listed twice, as a table and as its attachment to the table it is part of; only the first is a table.
want_tables=$(
	decrypt "$set_dir/db.dump.enc" | {
		pg_restore --list | awk '$0 !~ /^;/ && $4 == "TABLE" && $5 != "DATA" && $5 != "ATTACH" { n++ } END { print n + 0 }'
		cat > /dev/null
	}
)
have_tables=$(sql "select count(*) from pg_class c join pg_namespace n on n.oid = c.relnamespace where c.relkind in ('r','p') and n.nspname not in ('pg_catalog','information_schema') and n.nspname not like 'pg_toast%'")
[ "$have_tables" = "$want_tables" ] || fail "the restored database has $have_tables tables and the dump lists $want_tables"

want_schema=$(json_get "$set_dir/manifest.json" schema)
if [ -n "$want_schema" ]; then
	have_schema=$(sql "select count(*) || ' migrations, newest ' || coalesce(max(version)::text, 'none') from kernel.schema_migrations")
	[ "$have_schema" = "$want_schema" ] || fail "the restored ledger says '$have_schema' and the manifest says '$want_schema'"
fi

# What the dump does not carry, and restore.sh applies from the server's own script, is there: the database is not open to everyone,
# each login has its limits in this database, and the guard against DDL is an event trigger.
open_to_all=$(sql "select count(*) from pg_database d, aclexplode(coalesce(d.datacl, acldefault('d', d.datdba))) a where d.datname = current_database() and a.grantee = 0")
[ "$open_to_all" = 0 ] || fail "the restored database grants rights to everyone (PUBLIC): the database's settings were not applied"
login_settings=$(sql "select count(*) from pg_db_role_setting s join pg_database d on d.oid = s.setdatabase where d.datname = current_database() and s.setconfig::text like '%transaction_timeout%'")
[ "$login_settings" -gt 0 ] || fail "the restored database holds no per-login settings: the database's settings were not applied"
guard=$(sql "select count(*) from pg_event_trigger where evtname = 'lw_refuse_ddl' and evtenabled = 'O'")
[ "$guard" = 1 ] || fail "the restored database has no enabled event trigger that refuses DDL from the application logins"

# The blobs are checked where they are kept, not copied.
if [ -f "$set_dir/blob.index" ]; then
	check_index "$set_dir/blob.index" || fail "the blob index names a path outside the blob store"
	[ "$(wc -l < "$set_dir/blob.index" | tr -d ' ')" = "$(json_get "$set_dir/manifest.json" blob_files)" ] || fail "the blob index and the manifest disagree on how many objects the set holds"
	check_blobs "$BACKUP_DIR/blobs/objects" "$set_dir/blob.index" || fail "an object of the set's blob index is missing from the copy or is not the one recorded"
	if [ "$(sql "select to_regclass('kernel.blob_objects') is not null")" = t ]; then
		sql "select './' || store_key || chr(9) || size from kernel.blob_objects where store = '$BLOB_STORE' and state = 'live'" > "$scratch/live.unsorted" || fail "the restored database's objects could not be read"
		sort "$scratch/live.unsorted" > "$scratch/live"
		cut -f1,2 "$set_dir/blob.index" | comm -23 "$scratch/live" - > "$scratch/lost"
		[ ! -s "$scratch/lost" ] || fail "the restored database lists $(wc -l < "$scratch/lost" | tr -d ' ') objects the set does not hold"
	fi
fi

# The Git bundles. The copy holds what the set's index says; each bundle decrypts to the bytes its name says, verifies, unpacks into a
# scratch repository, holds every object its refs reach, and holds exactly the refs the set's manifest lists for each repository
# that names it. Every repository the restored database lists is in the manifest. The image's Git reads the bundles; the server's own
# git-restore, which needs a newer one, makes a real disk.
git_repos=0
if [ "$(json_get "$set_dir/manifest.json" git_mode)" = bundles ]; then
	need git
	gm="$set_dir/git.manifest.tsv"
	[ -f "$gm" ] && [ -f "$set_dir/git.index" ] || fail "the set says it holds Git bundles and its manifest or index is missing"
	git_manifest_ok "$gm" || fail "the Git bundle manifest of the set is not whole"
	check_index "$set_dir/git.index" || fail "the Git index names a path outside the Git copy"
	check_blobs "$BACKUP_DIR/git" "$set_dir/git.index" || fail "a Git bundle of the set is missing from the copy or is not the one recorded"
	mkdir -p "$scratch/git"
	awk -F '\t' '$1 == "repo" && $7 != "-" { print $2 " " $3 " " $8 " " $4 }' "$gm" > "$scratch/git/repos"
	awk '{ print $3 " " $4 }' "$scratch/git/repos" | sort -u > "$scratch/git/bundles"
	[ "$(wc -l < "$scratch/git/bundles" | tr -d ' ')" = "$(wc -l < "$set_dir/git.index" | tr -d ' ')" ] || fail "the Git index and the manifest disagree on how many bundles the set holds"
	while read -r sha format <&4; do
		b="$scratch/git/b.bundle"
		decrypt "$BACKUP_DIR/git/bundles/$sha.enc" > "$b" || fail "a Git bundle cannot be decrypted"
		[ "$(sha256_of "$b")" = "$sha" ] || fail "a Git bundle is not the one its name says"
		rm -rf "${scratch:?}/git/r"
		git init --bare --quiet --object-format="$format" "$scratch/git/r" || fail "the scratch repository could not be made"
		git -C "$scratch/git/r" bundle verify "$b" > /dev/null 2>&1 || fail "a Git bundle does not verify"
		git -C "$scratch/git/r" bundle unbundle "$b" > /dev/null 2>&1 || fail "a Git bundle does not unpack"
		git -C "$scratch/git/r" bundle list-heads "$b" > "$scratch/git/listed" || fail "a Git bundle's refs cannot be listed"
		awk '$2 != "HEAD"' "$scratch/git/listed" | sort > "$scratch/git/heads"
		while read -r hash _; do
			git -C "$scratch/git/r" rev-list --objects "$hash" > /dev/null 2>&1 || fail "a Git bundle lacks an object a ref of it reaches"
		done < "$scratch/git/heads"
		awk -v s="$sha" '$3 == s { print $1 " " $2 }' "$scratch/git/repos" > "$scratch/git/of"
		while read -r org id <&3; do
			awk -F '\t' -v o="$org" -v i="$id" '$1 == "ref" && $2 == o && $3 == i { print $4 " " $5 }' "$gm" | sort > "$scratch/git/want"
			cmp -s "$scratch/git/want" "$scratch/git/heads" || fail "a Git bundle's refs are not the refs the manifest lists for a repository"
			git_repos=$((git_repos + 1))
		done 3< "$scratch/git/of"
	done 4< "$scratch/git/bundles"
	if [ "$(sql "select to_regclass('git.repositories') is not null")" = t ]; then
		written_epoch=$(git_manifest_epoch "$gm") || fail "the Git bundle manifest has no time"
		platform_repositories "$((written_epoch - git_margin_minutes * 60))" "$scratch/git/due" || fail "the restored database's repositories could not be read"
		git_manifest_repos "$gm" > "$scratch/git/held"
		left_out=$(comm -23 "$scratch/git/due" "$scratch/git/held" | wc -l | tr -d ' ')
		[ "$left_out" = 0 ] || fail "the restored database lists $left_out repositories the set does not hold"
	fi
	say "the Git bundles hold the refs of $git_repos repositories"
fi

result passed "the set $stamp restored: $have_tables tables"
say "the restore drill passed for $stamp ($have_tables tables)"
