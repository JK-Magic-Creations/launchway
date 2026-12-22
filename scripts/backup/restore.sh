#!/bin/sh
# Restores one set into an empty database, and optionally its blobs and its Git bundles into empty directories. The target database is the one libpq
# names (PGHOST, PGPORT, PGUSER, PGDATABASE, PGPASSFILE). The login must be a superuser: a dump holds an event trigger, which only a
# superuser can make, and the database's own settings are made by it too.
#
#   restore.sh SETDIR [--blobs-to DIR] [--git-bundles-to DIR] [--accept-incomplete]
#
# --git-bundles-to writes the set's bundles and manifest as the Git server wrote them; `server git-restore` (which runs Git as the
# server does) makes the Git disk from them, and `server storage-adopt` then tells the database that disk is its own.
#
# It never writes over data: it refuses a database that holds a table or that another client is connected to, and a blob directory
# that holds an object. To replace a live installation, restore beside it and point the server at what was restored. It checks the
# set's checksums and their HMAC first, and refuses a set that says it is incomplete unless --accept-incomplete is given. It then
# makes the four logins the server names (RESTORE_OWNER_LOGIN, RESTORE_APP_LOGIN, RESTORE_READ_LOGIN, RESTORE_ERASE_LOGIN, all
# required) and the roles the dump names that the server lacks, without a login (the operator gives them passwords), restores in one
# transaction that stops at the first error, and runs what the server's own database-script prints for the database's settings
# (access.sql: who may connect, the limits of each login; and, with RESTORE_BACKUP_LOGIN, backup.sql), because a dump does not carry
# them. Each restored blob is compared with the SHA-256 the set recorded. Run it as the user and group the server runs as, so the
# server can read the blobs it restores.
#
# Exit codes: 0 done; 1 failed; 2 not set up right or refused.
# shellcheck source-path=SCRIPTDIR source=lib.sh
. "$(dirname "$0")/lib.sh"

usage="usage: restore.sh SETDIR [--blobs-to DIR] [--git-bundles-to DIR] [--accept-incomplete]"
[ "$#" -ge 1 ] || die "$usage" 2
set_dir=$1
shift
blobs_to=
git_to=
accept_incomplete=
while [ "$#" -gt 0 ]; do
	case "$1" in
		--blobs-to)
			[ "$#" -ge 2 ] || die "$usage" 2
			blobs_to=$2
			shift 2
			;;
		--git-bundles-to)
			[ "$#" -ge 2 ] || die "$usage" 2
			git_to=$2
			shift 2
			;;
		--accept-incomplete)
			accept_incomplete=1
			shift
			;;
		*) die "unknown argument $1" 2 ;;
	esac
done

require_settings
need pg_restore psql awk
[ -f "$set_dir/manifest.json" ] || die "$set_dir is not a finished set" 2

for v in RESTORE_OWNER_LOGIN RESTORE_APP_LOGIN RESTORE_READ_LOGIN RESTORE_ERASE_LOGIN; do
	eval "[ -n \"\${$v:-}\" ]" || die "$v is not set: restore makes the logins the server uses" 2
done
[ "$(sql 'select rolsuper from pg_roles where rolname = current_user')" = t ] ||
	die "the restore login is not a superuser: the dump holds an event trigger, and the database's settings, which only a superuser makes" 2

check_set_files "$set_dir" || die "the set's files do not match its checksums, or the checksums are not the ones the passphrase made" 1
[ "$(json_get "$set_dir/manifest.json" complete)" = true ] || [ -n "$accept_incomplete" ] ||
	die "this set says it is incomplete; restore another, or say --accept-incomplete" 2

# Everything that would refuse the restore is looked at before anything is written, in the database that is then written: it is named
# once, from the connection itself, because libpq may take it from a service file or from the login's name.
db=$(sql 'select current_database()') || die "the target database could not be asked its name" 2
export PGDATABASE="$db"
encoding=$(sql 'select pg_encoding_to_char(encoding) from pg_database where datname = current_database()') || die "the target database could not be asked its encoding" 2
[ "$encoding" = UTF8 ] || die "the target database is $encoding, not UTF8: make it with ENCODING 'UTF8'" 2
tables=$(sql "select count(*) from pg_class c join pg_namespace n on n.oid = c.relnamespace where c.relkind in ('r','p') and n.nspname not in ('pg_catalog','information_schema') and n.nspname not like 'pg_toast%'")
[ "$tables" = 0 ] || die "the target database is not empty ($tables tables): a restore goes into an empty database" 2
others=$(sql "select count(*) from pg_stat_activity where datname = current_database() and pid <> pg_backend_pid() and backend_type = 'client backend'")
[ "$others" = 0 ] || die "$others other clients are connected to the target database: a restore goes into a database nothing uses" 2
if [ -n "$blobs_to" ]; then
	[ -f "$set_dir/blob.index" ] || die "this set has no blob index (its blob store was an S3 bucket: restore the bucket)" 2
	check_index "$set_dir/blob.index" || die "the blob index names a path outside the blob store" 1
	if [ -d "$blobs_to/objects" ]; then
		[ -z "$(find "$blobs_to/objects" -type f | head -n 1)" ] || die "$blobs_to/objects is not empty" 2
	fi
fi

if [ -n "$git_to" ]; then
	[ "$(json_get "$set_dir/manifest.json" git_mode)" = bundles ] || die "this set holds no Git bundles" 2
	git_manifest_ok "$set_dir/git.manifest.tsv" || die "the Git bundle manifest of the set is not whole" 1
	check_index "$set_dir/git.index" || die "the Git index names a path outside the Git copy" 1
	[ ! -e "$git_to/manifest.tsv" ] || die "$git_to is not empty" 2
	if [ -d "$git_to/bundles" ]; then
		[ -z "$(find "$git_to/bundles" -type f | head -n 1)" ] || die "$git_to is not empty" 2
	fi
fi

scratch=$(mktemp -d)
trap 'rm -rf "${scratch:?}"' EXIT

# The roles the dump names (owners and grantees) that this server does not have. (pg_restore stops reading after the definitions, so the
# rest is drained: otherwise the decryption is cut off and reports a failure of its own.)
decrc="$scratch/decrypt.rc"
{
	decrypt "$set_dir/db.dump.enc" || echo "$?" > "$decrc"
} | {
	pg_restore --schema-only --file="$scratch/schema.sql" && cat > /dev/null
} || die "the dump's definitions could not be read" 1
[ ! -s "$decrc" ] || die "the dump could not be decrypted" 1
roles=$(sed -n -e 's/.* OWNER TO \([a-z_][a-z0-9_]*\);$/\1/p' -e 's/^GRANT .* TO \([a-z_][a-z0-9_]*\)\(;\| WITH .*\)$/\1/p' -e 's/^ALTER DEFAULT PRIVILEGES .* TO \([a-z_][a-z0-9_]*\);$/\1/p' "$scratch/schema.sql" | sort -u)
# The owner of an event trigger must be a superuser, so a role the dump names as one is made a superuser (still without a login).
trigger_owners=$(sed -n 's/^ALTER EVENT TRIGGER .* OWNER TO \([a-z_][a-z0-9_]*\);$/\1/p' "$scratch/schema.sql" | sort -u)
create_role() { # NAME ATTRIBUTES
	printf '%s\n' "select format('create role %I $2', :'r') where not exists (select 1 from pg_roles where rolname = :'r') \\gexec" |
		psql --no-psqlrc --quiet --set ON_ERROR_STOP=1 --set "r=$1" > /dev/null || die "the role $1 could not be created" 1
}
for role in $trigger_owners; do
	create_role "$role" "nologin superuser"
done
for role in $RESTORE_OWNER_LOGIN $RESTORE_APP_LOGIN $RESTORE_READ_LOGIN $RESTORE_ERASE_LOGIN ${RESTORE_BACKUP_LOGIN:-} $roles; do
	case "$role" in PUBLIC | CURRENT_USER | CURRENT_ROLE | SESSION_USER) continue ;; esac
	create_role "$role" nologin
done

say "restoring the database from $(basename "$set_dir")"
{
	decrypt "$set_dir/db.dump.enc" || echo "$?" > "$decrc"
} | pg_restore --single-transaction --exit-on-error --no-password --dbname="$db" || die "pg_restore failed" 1
[ ! -s "$decrc" ] || die "the dump could not be decrypted" 1

# What a dump does not carry: the database's own rights and the settings of each login in it. The server prints them; the parts of its
# output that set the database up for its first use (database.sql) are in the dump already, as objects, and are not run again.
say "applying the database's settings"
set -- -owner-login "$RESTORE_OWNER_LOGIN" -app-login "$RESTORE_APP_LOGIN" -read-login "$RESTORE_READ_LOGIN" -erase-login "$RESTORE_ERASE_LOGIN"
[ -z "${RESTORE_BACKUP_LOGIN:-}" ] || set -- "$@" -backup-login "$RESTORE_BACKUP_LOGIN"
"$server_bin" database-script "$@" > "$scratch/settings.sql" || die "the server could not print the database's settings" 1
awk '/^-- [a-z]+\.sql$/ { keep = ($2 != "database.sql") } keep' "$scratch/settings.sql" |
	psql --no-psqlrc --quiet --set ON_ERROR_STOP=1 --no-password --dbname="$db" > /dev/null || die "the database's settings could not be applied" 1

if [ -n "$blobs_to" ]; then
	# The server reads its blobs as their owner and its group, so they are made as the store makes them.
	umask 027
	mkdir -p "$blobs_to/objects"
	while IFS="$TAB" read -r rel size sum; do
		mkdir -p "$blobs_to/objects/$(dirname "$rel")"
		cp "$BACKUP_DIR/blobs/objects/$rel" "$blobs_to/objects/$rel" 2> /dev/null || die "a blob of the set is missing from the copy" 1
		chmod 0640 "$blobs_to/objects/$rel"
		[ "$(file_bytes "$blobs_to/objects/$rel")" = "$size" ] && [ "$(sha256_of "$blobs_to/objects/$rel")" = "$sum" ] ||
			die "a blob of the copy is not the one the set recorded" 1
	done < "$set_dir/blob.index"
	say "restored $(wc -l < "$set_dir/blob.index" | tr -d ' ') blobs"
fi
if [ -n "$git_to" ]; then
	umask 027
	mkdir -p "$git_to/bundles"
	while IFS="$TAB" read -r rel _ _; do
		sha=$(basename "$rel" .enc)
		decrypt "$BACKUP_DIR/git/$rel" > "$git_to/bundles/$sha.bundle" || die "a Git bundle of the set cannot be read from the copy" 1
		[ "$(sha256_of "$git_to/bundles/$sha.bundle")" = "$sha" ] || die "a Git bundle of the copy is not the one its name says" 1
	done < "$set_dir/git.index"
	# The manifest goes last: a directory that has one holds every bundle it names.
	cp "$set_dir/git.manifest.tsv" "$git_to/manifest.tsv"
	chmod 0640 "$git_to/manifest.tsv"
	say "restored the Git bundles of $(git_count "$git_to/manifest.tsv" repo) repositories; make the disk from them with server git-restore"
fi
say "restore finished"
