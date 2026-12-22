#!/bin/sh
# The nightly backup: a dump of the database, encrypted and proven readable, with a copy of the blob store, kept as one set that
# exists only when it was written whole. See lib.sh for the settings and for how to read a set without this program.
#
# What it does, in order, and why:
#   1. takes a lock, so two backups never run at once;
#   2. refuses to start when the volume is short of space (the larger of BACKUP_MIN_FREE_MB and twice the last dump), before
#      it writes a byte, and leaves every older set as it is;
#   3. dumps the database (pg_dump, custom format: one moment of the database, whatever is written meanwhile) straight into the
#      encrypted file, so the plain dump never touches a disk, and takes the SHA-256 of the plain bytes as they pass;
#   4. proves the encrypted file: decrypted, it gives the bytes that passed, and pg_restore lists its contents;
#   5. copies the blob store's objects that are not yet in the copy (objects never change once written, so the copy only adds; it
#      is taken after the dump), compares each copy with its original, and writes the set's index of every object with its
#      SHA-256; then checks that every object the database calls live is in that index;
#   6. writes the set's manifest and checksums, and only then moves the set into place: a set in daily/ was written whole;
#   7. on the weekly day (BACKUP_WEEKLY_DAY, 1 Monday to 7 Sunday; default 7, UTC) copies the set to weekly/;
#   8. removes sets beyond the keep counts, and blobs no kept set names, never the newest set, and never when this backup failed.
#
# A set that lacks something the database lists is kept, because what it has is worth keeping, but it says "complete": false, the
# program exits 4 and nothing older is removed.
#
# Exit codes: 0 done; 1 failed (nothing older was touched); 2 not set up right; 3 too little free space; 4 the set is incomplete.
# shellcheck source-path=SCRIPTDIR source=lib.sh
. "$(dirname "$0")/lib.sh"

require_settings
need pg_dump pg_restore psql flock find df awk sort comm cmp tee mkfifo xargs
if [ -n "${BACKUP_BLOB_DIR:-}" ]; then
	[ -d "$BACKUP_BLOB_DIR/objects" ] || die "BACKUP_BLOB_DIR has no objects directory: it is not a blob store" 2
fi
mkdir -p "$BACKUP_DIR/daily" "$BACKUP_DIR/weekly" "$BACKUP_DIR/blobs"

exec 9> "$BACKUP_DIR/.lock"
flock -n 9 || die "another backup is running" 1

# A set is named for the second it was started in; when that name is taken, for the next one that is free.
now=$(date -u +%s)
stamp=$(date -u -d "@$now" +%Y%m%dT%H%M%SZ)
while [ -e "$BACKUP_DIR/daily/$stamp" ] || [ -e "$BACKUP_DIR/weekly/$stamp" ]; do
	now=$((now + 1))
	stamp=$(date -u -d "@$now" +%Y%m%dT%H%M%SZ)
done
started=$(date -u +%Y-%m-%dT%H:%M:%SZ)
work="$BACKUP_DIR/daily/$stamp.partial"
status="$BACKUP_DIR/status"

record() {
	{
		printf 'result=%s\n' "$1"
		printf 'attempted_at=%s\n' "$started"
		printf 'reason=%s\n' "$2"
		if [ "$1" = ok ]; then
			printf 'last_success=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
			printf 'last_set=%s\n' "$stamp"
		elif [ -f "$status" ]; then
			sed -n -e '/^last_success=/p' -e '/^last_set=/p' "$status"
		fi
	} > "$status.new"
	mv "$status.new" "$status"
}

finished=0
fail() {
	finished=1
	record failed "$1"
	rm -rf "${work:?}"
	die "$1" "${2:-1}"
}
# Whatever ends this program before it says it is done (a signal, a command that failed under set -e) leaves the status saying so and
# no half-made set behind. A finished backup, and fail, set finished first.
ended() {
	code=$?
	if [ "$finished" != 1 ]; then
		finished=1
		record failed "the backup ended before it finished (exit status $code)"
		rm -rf "${work:?}"
	fi
}
trap ended EXIT
trap 'exit 143' TERM
trap 'exit 130' INT
trap 'exit 129' HUP

# 2. The free-space guard.
last=$(newest_set)
need_mb=$min_free_mb
if [ -n "$last" ] && [ -f "$last/db.dump.enc" ]; then
	twice=$(($(file_bytes "$last/db.dump.enc") / 524288 + 1))
	[ "$twice" -le "$need_mb" ] || need_mb=$twice
fi
have_mb=$(free_mb "$BACKUP_DIR")
[ "$have_mb" -ge "$need_mb" ] || fail "the volume has $have_mb MiB free and a backup needs $need_mb" 3

find "$BACKUP_DIR/daily" "$BACKUP_DIR/weekly" -mindepth 1 -maxdepth 1 -type d -name '*.partial' -exec rm -rf {} +
mkdir -p "$work"
say "backup $stamp started"

# What this set lacks, one reason per line; empty when it lacks nothing.
missing="$work/missing"
: > "$missing"

# 3. The dump, encrypted as it is written, its plain bytes summed as they pass.
dumprc="$work/dump.rc"
mkfifo "$work/dump.fifo"
sha256sum < "$work/dump.fifo" > "$work/dump.sha" &
summer=$!
{
	pg_dump --format=custom --compress=6 || echo "$?" > "$dumprc"
} | tee "$work/dump.fifo" | encrypt "$work/db.dump.enc" || fail "the dump could not be encrypted"
wait "$summer" || fail "the dump could not be summed"
[ ! -s "$dumprc" ] || fail "pg_dump failed"
[ -s "$work/db.dump.enc" ] || fail "the dump is empty"
written_sha=$(awk '{ print $1 }' "$work/dump.sha")
rm -f "${work:?}/dump.fifo" "${work:?}/dump.sha"

# 4. Prove it: what decrypts is what was written, and pg_restore reads its list of contents. (pg_restore stops reading after the
# list, so the rest is drained: otherwise the decryption is cut off and reports a failure of its own.)
decrc="$work/decrypt.rc"
plain_sha=$(
	{
		decrypt "$work/db.dump.enc" || echo "$?" > "$decrc"
	} | sha256sum | awk '{ print $1 }'
)
[ ! -s "$decrc" ] || fail "the encrypted dump cannot be decrypted"
[ "$plain_sha" = "$written_sha" ] || fail "the encrypted dump does not decrypt to the bytes pg_dump wrote"
{
	decrypt "$work/db.dump.enc" || echo "$?" > "$decrc"
} | {
	pg_restore --list > "$work/toc.txt" && cat > /dev/null
} || fail "the encrypted dump cannot be decrypted and listed"
[ ! -s "$decrc" ] || fail "the encrypted dump cannot be decrypted"
entries=$(awk '$0 !~ /^;/ { n++ } END { print n + 0 }' "$work/toc.txt")
[ "$entries" -gt 0 ] || fail "the dump lists no object"
rm -f "${work:?}/decrypt.rc" "${work:?}/dump.rc" "${work:?}/toc.txt"
say "the dump is encrypted and lists $entries objects"

server_version=$(sql 'show server_version') || fail "the database could not be asked its version"
ledger=$(sql "select to_regclass('kernel.schema_migrations') is not null") || fail "the database could not be asked for its migrations"
schema=
if [ "$ledger" = t ]; then
	schema=$(sql "select count(*) || ' migrations, newest ' || coalesce(max(version)::text, 'none') from kernel.schema_migrations") || fail "the ledger of migrations could not be read"
fi

# The files under a directory with their sizes, sorted. A file removed while it is being listed ends the listing with an error, so
# it is tried again.
index_of() {
	tries=0
	until (cd "$1" && find . -type f ! -name '.tmp~*' -exec stat -c '%n	%s' {} +) > "$2.unsorted"; do
		tries=$((tries + 1))
		[ "$tries" -lt 3 ] || return 1
	done
	sort "$2.unsorted" > "$2"
	rm -f "${2:?}.unsorted"
}

# 5. The blob store.
blob_mode=external
blob_files=0
blob_bytes=0
if [ -n "${BACKUP_BLOB_DIR:-}" ]; then
	blob_mode=directory
	have_mb=$(free_mb "$BACKUP_DIR")
	[ "$have_mb" -ge "$min_free_mb" ] || fail "the volume has $have_mb MiB free before the blob copy and a backup needs $min_free_mb" 3
	src="$BACKUP_BLOB_DIR/objects"
	dst="$BACKUP_DIR/blobs/objects"
	mkdir -p "$dst"
	# The objects the database calls live in this store, asked before the store is listed.
	has_objects=$(sql "select to_regclass('kernel.blob_objects') is not null") || fail "the database could not be asked for its objects"
	: > "$work/live.unsorted"
	if [ "$has_objects" = t ]; then
		sql "select './' || store_key || chr(9) || size from kernel.blob_objects where store = '$BLOB_STORE' and state = 'live'" > "$work/live.unsorted" || fail "the objects the database lists could not be read"
	fi
	sort "$work/live.unsorted" > "$work/live"
	index_of "$src" "$work/src.index" || fail "the blob store cannot be listed"
	index_of "$dst" "$work/mirror.index" || fail "the blob copy cannot be listed"
	cut -f1 "$work/src.index" > "$work/src.paths"
	cut -f1 "$work/mirror.index" > "$work/mirror.paths"
	# An object that is in both and differs in size is a store that rewrote an object: never a thing to copy over.
	comm -23 "$work/src.index" "$work/mirror.index" | cut -f1 | comm -12 - "$work/mirror.paths" > "$work/differ"
	[ ! -s "$work/differ" ] || fail "the copy of an object differs in size from the store's: $(head -n 1 "$work/differ")"
	comm -23 "$work/src.paths" "$work/mirror.paths" > "$work/new"
	copied=0
	while IFS= read -r rel; do
		mkdir -p "$dst/$(dirname "$rel")"
		# The copy is compared with its original before it takes its name. An object removed since it was listed is left out: the
		# check against the database below says whether that matters.
		if cp "$src/$rel" "$dst/$rel.tmp~" 2> /dev/null && cmp -s "$src/$rel" "$dst/$rel.tmp~"; then
			mv "$dst/$rel.tmp~" "$dst/$rel"
			copied=$((copied + 1))
		else
			rm -f "${dst:?}/${rel:?}.tmp~"
			[ ! -e "$src/$rel" ] || fail "an object could not be copied"
		fi
	done < "$work/new"
	# The set's index: every object of the store that the copy holds, with its size and SHA-256. An object never changes, so the
	# sum the previous set recorded is taken over; only objects new since then are read.
	previous=/dev/null
	if [ -n "$last" ] && [ "$(json_get "$last/manifest.json" format)" = "$SET_FORMAT" ] && [ -f "$last/blob.index" ]; then
		previous="$last/blob.index"
	fi
	index_of "$dst" "$work/mirror.index" || fail "the blob copy cannot be listed"
	cut -f1 "$work/mirror.index" > "$work/mirror.paths"
	comm -12 "$work/src.paths" "$work/mirror.paths" > "$work/held"
	cut -f1 "$previous" | sort | comm -13 - "$work/held" > "$work/unsummed"
	(cd "$dst" && tr '\n' '\0' < "$work/unsummed" | xargs -0 -r sha256sum) > "$work/sums" || fail "the blob copy cannot be read back"
	# sha256sum writes 64 digits, two spaces and the path.
	{
		cat "$previous"
		awk -v OFS='\t' '{ print substr($0, 67), "-", substr($0, 1, 64) }' "$work/sums"
	} | awk -F '\t' -v OFS='\t' '
		FILENAME == "-" { sum[$1] = $3; next }
		FILENAME == ARGV[2] { size[$1] = $2; next }
		{ if (!($1 in sum)) bad = 1; print $1, size[$1], sum[$1] }
		END { exit bad }' - "$work/mirror.index" "$work/held" > "$work/blob.index" || fail "the blob index could not be made"
	cut -f1,2 "$work/blob.index" | comm -23 "$work/live" - > "$work/lost"
	if [ -s "$work/lost" ]; then
		printf '%s objects the database lists are not in the blob store, or have another size there\n' "$(wc -l < "$work/lost" | tr -d ' ')" >> "$missing"
	fi
	blob_files=$(wc -l < "$work/blob.index" | tr -d ' ')
	blob_bytes=$(awk -F '\t' '{ s += $2 } END { printf "%d", s }' "$work/blob.index")
	for f in live.unsorted live src.index src.paths mirror.index mirror.paths differ new held unsummed sums lost; do
		rm -f "${work:?}/${f:?}"
	done
	say "the blob copy holds $blob_files objects ($copied new)"
fi

# 6. The manifest, the checksums, and the move into place.
complete=true
reason=
if [ -s "$missing" ]; then
	complete=false
	reason=$(tr '\n' ';' < "$missing")
fi
rm -f "${work:?}/missing"
{
	printf '{\n'
	printf '  "format": %s,\n' "$SET_FORMAT"
	printf '  "stamp": "%s",\n' "$stamp"
	printf '  "started_at": "%s",\n' "$started"
	printf '  "finished_at": "%s",\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
	printf '  "complete": %s,\n' "$complete"
	printf '  "cipher": "aes-256-cbc",\n'
	printf '  "kdf": "pbkdf2-sha256",\n'
	printf '  "iterations": %s,\n' "$KDF_ITER"
	printf '  "server_version": "%s",\n' "$server_version"
	printf '  "schema": "%s",\n' "$schema"
	printf '  "dump_entries": %s,\n' "$entries"
	printf '  "dump_bytes": %s,\n' "$(file_bytes "$work/db.dump.enc")"
	printf '  "plain_sha256": "%s",\n' "$plain_sha"
	printf '  "blob_mode": "%s",\n' "$blob_mode"
	printf '  "blob_files": %s,\n' "$blob_files"
	printf '  "blob_bytes": %s\n' "$blob_bytes"
	printf '}\n'
} > "$work/manifest.json"
(cd "$work" && sha256sum -- * > SHA256SUMS.new && mv SHA256SUMS.new SHA256SUMS)
mac_of "$work/SHA256SUMS" > "$work/SHA256SUMS.hmac" || fail "the checksums could not be authenticated"
sync
mv "$work" "$BACKUP_DIR/daily/$stamp"
final="$BACKUP_DIR/daily/$stamp"

if [ "$complete" != true ]; then
	finished=1
	record incomplete "$reason"
	die "the set $stamp is incomplete and nothing older was removed: $reason" 4
fi

# 7. The weekly copy.
if [ "$(date -u +%u)" = "$weekly_day" ]; then
	cp -a "$final" "$BACKUP_DIR/weekly/$stamp.partial"
	mv "$BACKUP_DIR/weekly/$stamp.partial" "$BACKUP_DIR/weekly/$stamp"
	say "weekly copy made"
fi

# 8. Pruning: only after this set is in place, and never the newest.
prune() {
	set_dirs "$1" | tail -n +"$(($2 + 1))" | while read -r d; do
		[ "$(basename "$d")" != "$stamp" ] || continue
		rm -rf "${d:?}"
		say "removed the set $(basename "$d") from $1"
	done
}
prune daily "$keep_daily"
prune weekly "$keep_weekly"
if [ -n "${BACKUP_BLOB_DIR:-}" ]; then
	kept="$BACKUP_DIR/blobs/.kept"
	: > "$kept"
	for kind in daily weekly; do
		set_dirs "$kind" | while read -r d; do
			if [ -f "$d/blob.index" ]; then cut -f1 "$d/blob.index" >> "$kept"; fi
		done
	done
	sort -u "$kept" -o "$kept"
	objects="$BACKUP_DIR/blobs/objects"
	(cd "$objects" && find . -type f ! -name '.tmp~*' | sort) | comm -23 - "$kept" | while IFS= read -r rel; do
		rm -f "${objects:?}/${rel:?}"
	done
	rm -f "${kept:?}"
fi

finished=1
record ok "a set of $entries dump objects and $blob_files blobs"
say "backup $stamp finished"
