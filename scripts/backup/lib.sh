#!/bin/sh
# Shared by backup.sh, restore-drill.sh and restore.sh: settings, messages and the few checks they all make. Sourced, never run.
#
# Every setting is an environment variable; every secret is a file the variable names, so no secret is in a command line or in
# the environment of a child process. The database login is the one libpq reads (PGHOST, PGPORT, PGUSER, PGDATABASE, and
# PGPASSFILE or a service file for the password).
#
#   BACKUP_DIR            where the sets are kept (a volume of its own); required
#   BACKUP_KEY_FILE       the file that holds the passphrase of the encrypted dump, readable by its owner only; required
#   BACKUP_BLOB_DIR       the blob store's directory (the server's -blob-dir), copied into BACKUP_DIR/blobs; when it is unset the
#                         blob store is an S3-compatible bucket, which the backup does not copy and the manifest says so
#   BACKUP_GIT_BUNDLE_DIR the directory the Git server writes its bundles and manifest into (its -git-bundle-dir); the backup checks
#                         the manifest is fresh and names every repository the database lists, and keeps the bundles, encrypted
#   BACKUP_GIT            "off" says this installation hosts no Git repositories; one of the two is required by the backup
#   BACKUP_GIT_BUNDLE_MAX_AGE_HOURS  how old the manifest may be (default 24)
#   BACKUP_GIT_BUNDLE_MARGIN_MINUTES a repository made less than this before the manifest's run need not be in it (default 120)
#   BACKUP_SERVER_BIN     the server program (default /opt/backup/server): it authenticates the checksums of a set
#   BACKUP_KEEP_DAILY     how many daily sets to keep (default 7)
#   BACKUP_KEEP_WEEKLY    how many weekly sets to keep (default 5)
#   BACKUP_KEEP_INCOMPLETE  how many incomplete daily sets to keep, the newest ones (default 3; at least the one just made)
#   BACKUP_MIN_FREE_MB    the least free space the volume must have before a backup starts (default 1024)
#   BACKUP_WEEKLY_DAY     the day of the week (1 Monday to 7 Sunday, UTC) that also makes a weekly copy (default 7)
#   BACKUP_MAX_AGE_HOURS  how old the newest set may be before the drill calls it stale (default 30)
#
# The encryption is OpenSSL's: aes-256-cbc, a key from the passphrase by PBKDF2 (SHA-256) with 200000 iterations and a random
# salt. Any machine with `openssl` can read a set without this program:
#   openssl enc -d -aes-256-cbc -pbkdf2 -iter 200000 -pass file:KEYFILE -in db.dump.enc | pg_restore -l
# shellcheck shell=sh

set -eu
# The sets are readable by their owner and their group: a restore is run as the server's user, in the group the jobs share with it.
umask 027
# Every sort and comparison of names is by bytes, whatever the machine's locale says.
LC_ALL=C
export LC_ALL

KDF_ITER=200000
SET_FORMAT=2
# The name the server gives its one blob store, as the database records it for each object.
BLOB_STORE=primary
TAB=$(printf '\t')

say() { printf '%s %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*"; }
die() {
	say "FAILED: $1" >&2
	exit "${2:-1}"
}

need() {
	for tool in "$@"; do
		command -v "$tool" > /dev/null 2>&1 || die "the program $tool is not installed" 2
	done
}

server_bin=${BACKUP_SERVER_BIN:-/opt/backup/server}

# require_settings checks the settings every script needs.
require_settings() {
	[ -n "${BACKUP_DIR:-}" ] || die "BACKUP_DIR is not set" 2
	[ -d "$BACKUP_DIR" ] || die "BACKUP_DIR is not a directory" 2
	[ -n "${BACKUP_KEY_FILE:-}" ] || die "BACKUP_KEY_FILE is not set" 2
	[ -s "$BACKUP_KEY_FILE" ] || die "BACKUP_KEY_FILE is missing or empty" 2
	[ -x "$server_bin" ] || die "the server program $server_bin is not here" 2
	need openssl sha256sum awk tr wc
	check_passphrase || die "BACKUP_KEY_FILE must hold one line of 32 to 1000 printable ASCII characters" 2
}

# check_passphrase holds the passphrase to what openssl and the server read the same way: one line (openssl takes only the first),
# of printable ASCII, 32 to 1000 characters, with at most the one newline that ends it.
check_passphrase() {
	[ "$(tr -d ' -~\n' < "$BACKUP_KEY_FILE" | wc -c | tr -d ' ')" = 0 ] &&
		awk 'length($0) < 32 || length($0) > 1000 { bad = 1 } END { exit bad || NR != 1 }' "$BACKUP_KEY_FILE"
}

keep_daily=${BACKUP_KEEP_DAILY:-7}
keep_weekly=${BACKUP_KEEP_WEEKLY:-5}
keep_incomplete=${BACKUP_KEEP_INCOMPLETE:-3}
min_free_mb=${BACKUP_MIN_FREE_MB:-1024}
max_age_hours=${BACKUP_MAX_AGE_HOURS:-30}
weekly_day=${BACKUP_WEEKLY_DAY:-7}
git_bundle_dir=${BACKUP_GIT_BUNDLE_DIR:-}
git_max_age_hours=${BACKUP_GIT_BUNDLE_MAX_AGE_HOURS:-24}
git_margin_minutes=${BACKUP_GIT_BUNDLE_MARGIN_MINUTES:-120}
export git_bundle_dir git_max_age_hours git_margin_minutes
export SET_FORMAT BLOB_STORE TAB keep_daily keep_weekly keep_incomplete min_free_mb max_age_hours weekly_day

# encrypt reads the plain bytes on standard input and writes the encrypted bytes to the file named.
encrypt() {
	openssl enc -aes-256-cbc -pbkdf2 -iter "$KDF_ITER" -salt -pass "file:$BACKUP_KEY_FILE" -out "$1"
}

# decrypt writes the plain bytes of the encrypted file named to standard output.
decrypt() {
	openssl enc -d -aes-256-cbc -pbkdf2 -iter "$KDF_ITER" -pass "file:$BACKUP_KEY_FILE" -in "$1"
}

# sql runs one query and prints its rows, nothing else. A statement that fails fails the command.
sql() {
	psql --no-psqlrc --quiet --tuples-only --no-align --set ON_ERROR_STOP=1 --command "$1"
}

# The checksums of a set are kept by SHA256SUMS, and SHA256SUMS by an HMAC of its own (SHA256SUMS.hmac), keyed from the passphrase by a
# derivation of its own, so a file that changed by accident is told from one that someone changed and then made the sums agree with.
# Without the passphrase the sums cannot be made again. The server program makes it, so no key is in any command line.
mac_of() {
	"$server_bin" backup-mac -key-file "$BACKUP_KEY_FILE" -file "$1"
}

# check_set_files says whether the files of a set are the ones its checksums name, and the checksums are the ones the passphrase made.
check_set_files() {
	[ -f "$1/SHA256SUMS" ] && [ -f "$1/SHA256SUMS.hmac" ] || return 1
	[ "$(mac_of "$1/SHA256SUMS")" = "$(cat "$1/SHA256SUMS.hmac")" ] || return 1
	(cd "$1" && sha256sum -c SHA256SUMS > /dev/null 2>&1)
}

# check_index says each line of a blob index is a path, a size and a sum, and that no path leads out of the directory it is read
# from: none is absolute, none has a .. part.
check_index() {
	awk -F '\t' 'NF != 3 || $1 !~ /^\.\// || $1 ~ /(^|\/)\.\.(\/|$)/ { bad = 1 } END { exit bad }' "$1"
}

# check_blobs DIR INDEX says every object of a blob index is under DIR with the size and the SHA-256 the index records.
check_blobs() {
	while IFS="$TAB" read -r rel size sum; do
		[ -f "$1/$rel" ] && [ "$(file_bytes "$1/$rel")" = "$size" ] && [ "$(sha256_of "$1/$rel")" = "$sum" ] || return 1
	done < "$2"
}

# A Git bundle manifest is the file the Git server writes (modules/git/role/bundle_manifest.go says its lines).
#
# git_manifest_ok says one is whole: its first two lines and its end line are there, and the end line's counts are the number of
# repositories, of refs, of carried-over entries and of missed repositories the lines before it hold.
git_manifest_ok() {
	awk -F '\t' 'NR == 1 { head = ($1 == "launchway-git-bundles" && $2 == "1"); next }
		NR == 2 { dated = ($1 == "written" && $2 ~ /^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z$/); next }
		$1 == "repo" { r++; if ($11 == "carried") c++; if (NF != 11) bad = 1; next }
		$1 == "ref" { f++; if (NF != 5) bad = 1; next }
		$1 == "missed" { m++; if (NF != 3) bad = 1; next }
		$1 == "end" { done = NR; bad = bad || NF != 5 || $2 != r + 0 || $3 != f + 0 || $4 != c + 0 || $5 != m + 0; next }
		{ bad = 1 }
		END { exit !(head && dated && !bad && done == NR) }' "$1"
}

# git_manifest_epoch prints when the run that wrote a manifest began, in seconds since the epoch.
git_manifest_epoch() {
	at=$(awk -F '\t' 'NR == 2 { sub(/T/, " ", $2); sub(/Z$/, "", $2); print $2 }' "$1")
	date -u -d "$at" +%s
}

# git_manifest_repos prints "organization repository" for each repository a manifest holds an entry of, sorted.
git_manifest_repos() {
	awk -F '\t' '$1 == "repo" { print $2 " " $3 }' "$1" | sort -u
}

# git_manifest_files prints "sha256 bytes" for each bundle a manifest names, and refuses a name that is not its checksum.
git_manifest_files() {
	awk -F '\t' '$1 == "repo" && $7 != "-" { if ($7 != $8 ".bundle" || $8 !~ /^[0-9a-f]+$/ || length($8) != 64) bad = 1; print $8 " " $9 }
		END { exit bad }' "$1" > "$1.files" || return 1
	sort -u "$1.files"
	rm -f "${1:?}.files"
}

# git_count prints how many lines of a kind a manifest has, or how many repo entries are carried over.
git_count() {
	awk -F '\t' -v k="$2" '(k == "carried" && $1 == "repo" && $11 == "carried") || $1 == k { n++ } END { print n + 0 }' "$1"
}

# platform_repositories prints "organization repository" for each repository the database lists on the platform's Git server, live or in
# the trash (both are on its disk), sorted; with a number of seconds since the epoch, only those made before it.
platform_repositories() {
	before=
	[ -z "${1:-}" ] || before="and r.created_at < to_timestamp($1)"
	sql "select r.org_id || ' ' || r.id from git.repositories r join git.servers s on s.org_id = r.org_id and s.id = r.git_server_id where s.run_by = 'platform' $before" > "$2.unsorted" || return 1
	sort "$2.unsorted" > "$2"
	rm -f "${2:?}.unsorted"
}

# free_mb prints the free space, in MiB, of the volume the directory is on.
free_mb() {
	df -Pk "$1" | awk 'NR == 2 { print int($4 / 1024) }'
}

# file_bytes prints the size of a file.
file_bytes() {
	wc -c < "$1" | tr -d ' '
}

# sha256_of prints the SHA-256 of a file.
sha256_of() {
	sha256sum "$1" | awk '{ print $1 }'
}

# set_dirs prints the finished sets of a kind (daily or weekly), newest first.
set_dirs() {
	found=$(find "$BACKUP_DIR/$1" -mindepth 1 -maxdepth 1 -type d -name '[0-9]*Z') || return 1
	printf '%s\n' "$found" | sort -r | while read -r d; do
		if [ -f "$d/manifest.json" ]; then printf '%s\n' "$d"; fi
	done
}

# newest_set prints the directory of the newest finished daily set, or nothing.
newest_set() {
	set_dirs daily | head -n 1
}

# json_get prints the value of a top-level key of a manifest this program wrote (one key and value per line).
json_get() {
	sed -n "s/^  \"$2\": \"\{0,1\}\([^\",]*\)\"\{0,1\},\{0,1\}\$/\1/p" "$1" | head -n 1
}
