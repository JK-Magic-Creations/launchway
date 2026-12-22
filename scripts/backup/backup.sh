#!/bin/sh
# The nightly backup: a dump of the database, encrypted and proven readable, with a copy of the blob store and of the Git
# repositories (as the bundles the Git server writes), kept as one set that is moved into place only once it was written and checked. See lib.sh for the settings and for how to read a set without this program.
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
#   6. copies the Git bundles that are not yet in the copy, encrypted, after checking that the Git server's manifest is fresh and
#      names every repository the database lists on it;
#   7. writes the set's manifest and checksums, and only then moves the set into place: a set in daily/ was written whole;
#   8. on the weekly day (BACKUP_WEEKLY_DAY, 1 Monday to 7 Sunday; default 7, UTC) copies the set to weekly/;
#   9. removes sets beyond the keep counts, and blobs and bundles no kept set names, never the newest set, and never when this backup failed.
#
# A set that lacks something the database lists is kept, because what it has is worth keeping, but it says "complete": false and the
# program exits 4. It takes no keep place and removes no newest complete set; of incomplete sets the newest few are kept.
#
# A volume too short for the new blobs or bundles makes an incomplete set of what there is room for, the dump among it.
#
# Exit codes: 0 done; 1 failed (nothing older was touched); 2 not set up right; 3 too little free space; 4 the set is incomplete.
# shellcheck source-path=SCRIPTDIR source=lib.sh
. "$(dirname "$0")/lib.sh"

require_settings
need pg_dump pg_restore psql flock find df awk sort comm cmp tee mkfifo xargs
if [ -n "${BACKUP_BLOB_DIR:-}" ]; then
	[ -d "$BACKUP_BLOB_DIR/objects" ] || die "BACKUP_BLOB_DIR has no objects directory: it is not a blob store" 2
fi
if [ -n "$git_bundle_dir" ]; then
	[ -d "$git_bundle_dir" ] || die "BACKUP_GIT_BUNDLE_DIR is not a directory" 2
elif [ "${BACKUP_GIT:-}" != off ]; then
	die "neither BACKUP_GIT_BUNDLE_DIR nor BACKUP_GIT=off is set: a backup leaves the Git repositories out only when it is told to" 2
fi
case "$git_max_age_hours:$git_margin_minutes" in *[!0-9:]* | :* | *:) die "the Git bundle age and margin are whole numbers" 2 ;; esac
mkdir -p "$BACKUP_DIR/daily" "$BACKUP_DIR/weekly" "$BACKUP_DIR/blobs" "$BACKUP_DIR/git/bundles"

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
	# The half-made set goes first: on a full volume the status cannot be written until it has.
	rm -rf "${work:?}"
	record failed "$1"
	die "$1" "${2:-1}"
}
# Whatever ends this program before it says it is done (a signal, a command that failed under set -e) leaves the status saying so and
# no half-made set behind. A finished backup, and fail, set finished first.
ended() {
	code=$?
	if [ "$finished" != 1 ]; then
		finished=1
		rm -rf "${work:?}"
		record failed "the backup ended before it finished (exit status $code)"
	fi
}
trap ended EXIT
trap 'exit 143' TERM
trap 'exit 130' INT
trap 'exit 129' HUP

# What a killed run left is removed first, under the lock: it is no set, and on a full volume it is what keeps the next backup out.
find "$BACKUP_DIR/daily" "$BACKUP_DIR/weekly" -mindepth 1 -maxdepth 1 -type d -name '*.partial' -exec rm -rf {} +
find "$BACKUP_DIR/git/bundles" -type f -name '*.partial' -exec rm -f {} +

# 2. The free-space guard.
last=$(newest_set)
need_mb=$min_free_mb
if [ -n "$last" ] && [ -f "$last/db.dump.enc" ]; then
	twice=$(($(file_bytes "$last/db.dump.enc") / 524288 + 1))
	[ "$twice" -le "$need_mb" ] || need_mb=$twice
fi
have_mb=$(free_mb "$BACKUP_DIR")
[ "$have_mb" -ge "$need_mb" ] || fail "the volume has $have_mb MiB free and a backup needs $need_mb" 3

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

# make_index DIR HELD PREVIOUS OUT writes the index of the files of a copy that HELD names (sorted paths under DIR): path, size and
# SHA-256. A file of a copy never changes, so the sum PREVIOUS recorded is taken over; only files new since then are read.
make_index() {
	index_of "$1" "$work/index.all" || return 1
	cut -f1 "$3" | sort | comm -13 - "$2" > "$work/index.unsummed"
	(cd "$1" && tr '\n' '\0' < "$work/index.unsummed" | xargs -0 -r sha256sum) > "$work/index.sums" || return 1
	# sha256sum writes 64 digits, two spaces and the path.
	{
		cat "$3"
		awk -v OFS='\t' '{ print substr($0, 67), "-", substr($0, 1, 64) }' "$work/index.sums"
	} | awk -F '\t' -v OFS='\t' '
		FILENAME == "-" { sum[$1] = $3; next }
		FILENAME == ARGV[2] { size[$1] = $2; next }
		{ if (!($1 in sum)) bad = 1; print $1, size[$1], sum[$1] }
		END { exit bad }' - "$work/index.all" "$2" > "$4" || return 1
	rm -f "${work:?}/index.all" "${work:?}/index.unsummed" "${work:?}/index.sums"
}

# The newest earlier set's sums are taken over only when its files are still the ones its passphrase authenticated; otherwise every
# file is read again, so a sum that changed on the volume is never carried into a new set.
trusted=
if [ -n "$last" ]; then
	if check_set_files "$last"; then
		trusted=$last
	else
		say "the set $(basename "$last") no longer matches its checksums: every file of the copies is read again"
	fi
fi

# previous_index NAME prints the index NAME of that set, or /dev/null.
previous_index() {
	if [ -n "$trusted" ] && [ "$(json_get "$trusted/manifest.json" format)" = "$SET_FORMAT" ] && [ -f "$trusted/$1" ]; then
		printf '%s\n' "$trusted/$1"
	else
		echo /dev/null
	fi
}

# lack records one thing this set lacks: the set is kept and says it is incomplete.
lack() { printf '%s\n' "$1" >> "$missing"; }

# room_for BYTES WHAT says whether the volume takes BYTES more and keeps the least free space; when it does not, the set lacks WHAT.
room_for() {
	have_mb=$(free_mb "$BACKUP_DIR")
	needs_mb=$(($1 / 1048576 + 1))
	[ "$have_mb" -ge "$((min_free_mb + needs_mb))" ] && return 0
	lack "the volume has $have_mb MiB free and $2 needs $needs_mb above the $min_free_mb that stay free: not copied"
	return 1
}

# 5. The blob store.
blob_mode=external
blob_files=0
blob_bytes=0
if [ -n "${BACKUP_BLOB_DIR:-}" ]; then
	blob_mode=directory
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
	# Short of space, nothing new is copied: the dump just proven is kept, in a set that says what it lacks.
	if [ -s "$work/new" ]; then
		new_bytes=$(comm -23 "$work/src.index" "$work/mirror.index" | awk -F '\t' '{ s += $2 } END { printf "%.0f", s }')
		if ! room_for "$new_bytes" "the new blobs"; then
			: > "$work/new"
		fi
	fi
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
	# The set's index: every object of the store that the copy holds, with its size and SHA-256.
	index_of "$dst" "$work/mirror.index" || fail "the blob copy cannot be listed"
	cut -f1 "$work/mirror.index" > "$work/mirror.paths"
	comm -12 "$work/src.paths" "$work/mirror.paths" > "$work/held"
	make_index "$dst" "$work/held" "$(previous_index blob.index)" "$work/blob.index" || fail "the blob index could not be made"
	cut -f1,2 "$work/blob.index" | comm -23 "$work/live" - > "$work/lost"
	if [ -s "$work/lost" ]; then
		printf '%s objects the database lists are not in the blob store, or have another size there\n' "$(wc -l < "$work/lost" | tr -d ' ')" >> "$missing"
	fi
	blob_files=$(wc -l < "$work/blob.index" | tr -d ' ')
	blob_bytes=$(awk -F '\t' '{ s += $2 } END { printf "%d", s }' "$work/blob.index")
	for f in live.unsorted live src.index src.paths mirror.index mirror.paths differ new held lost; do
		rm -f "${work:?}/${f:?}"
	done
	say "the blob copy holds $blob_files objects ($copied new)"
fi

# 6. The Git repositories. What is wrong with them makes the set incomplete and does not stop it: the database and the blobs of
# tonight are still worth keeping while the Git server is being mended.
git_mode=off
git_repos=0
git_carried=0
git_missed=0
git_too_new=0
git_written=none
has_git=$(sql "select to_regclass('git.repositories') is not null") || fail "the database could not be asked for its repositories"
if [ -z "$git_bundle_dir" ]; then
	if [ "$has_git" = t ]; then
		platform_repositories "" "$work/git.listed" || fail "the repositories the database lists could not be read"
		[ ! -s "$work/git.listed" ] || lack "the database lists $(wc -l < "$work/git.listed" | tr -d ' ') repositories on the platform's Git server and the backup was told there is no Git to keep"
	fi
else
	# A copy is read from here on: the server replaces its manifest by renaming over it.
	gm="$work/git.manifest.tsv"
	if ! cp "$git_bundle_dir/manifest.tsv" "$gm" 2> /dev/null || ! git_manifest_ok "$gm"; then
		rm -f "${gm:?}"
		git_mode=missing
		lack "the Git server has written no whole bundle manifest"
	else
		git_mode=bundles
		written_epoch=$(git_manifest_epoch "$gm") || fail "the Git bundle manifest has no time"
		now_epoch=$(date -u +%s)
		git_written=$(date -u -d "@$written_epoch" +%Y-%m-%dT%H:%M:%SZ)
		[ "$written_epoch" -le "$((now_epoch + 3600))" ] || lack "the Git bundle manifest is dated in the future"
		[ "$((now_epoch - written_epoch))" -le "$((git_max_age_hours * 3600))" ] || lack "the Git bundle manifest is older than $git_max_age_hours hours: the Git server's schedule has stopped"
		git_repos=$(git_count "$gm" repo)
		git_carried=$(git_count "$gm" carried)
		git_missed=$(git_count "$gm" missed)
		[ "$git_carried" = 0 ] || lack "$git_carried repositories could not be bundled at the last run and hold an older bundle"
		[ "$git_missed" = 0 ] || lack "$git_missed repositories could not be bundled at all"
		if [ "$has_git" = t ]; then
			# Every repository the database lists is in the manifest, but one so new that the run may not have seen it.
			platform_repositories "$((written_epoch - git_margin_minutes * 60))" "$work/git.due" || fail "the repositories the database lists could not be read"
			platform_repositories "" "$work/git.listed" || fail "the repositories the database lists could not be read"
			git_manifest_repos "$gm" > "$work/git.held"
			left_out=$(comm -23 "$work/git.due" "$work/git.held" | wc -l | tr -d ' ')
			[ "$left_out" = 0 ] || lack "the Git bundle manifest leaves out $left_out of the repositories the database lists"
			git_too_new=$(($(comm -23 "$work/git.listed" "$work/git.held" | wc -l) - left_out))
		fi
		git_manifest_files "$gm" > "$work/git.files" || fail "the Git bundle manifest names a bundle by something other than its checksum"
		new_bytes=$(while read -r sha bytes; do
			[ -f "$BACKUP_DIR/git/bundles/$sha.enc" ] || echo "$bytes"
		done < "$work/git.files" | awk '{ s += $1 } END { printf "%.0f", s }')
		room=1
		[ "$new_bytes" = 0 ] || room_for "$new_bytes" "the new Git bundles" || room=
		: > "$work/git.held"
		unread=0
		while read -r sha bytes; do
			dst="$BACKUP_DIR/git/bundles/$sha.enc"
			if [ ! -f "$dst" ]; then
				[ -n "$room" ] || continue
				src="$git_bundle_dir/bundles/$sha.bundle"
				if [ ! -f "$src" ] || [ "$(file_bytes "$src")" != "$bytes" ] || [ "$(sha256_of "$src")" != "$sha" ]; then
					unread=$((unread + 1))
					continue
				fi
				encrypt "$dst.partial" < "$src" || fail "a bundle could not be encrypted"
				[ "$(decrypt "$dst.partial" | sha256sum | awk '{ print $1 }')" = "$sha" ] || fail "an encrypted bundle does not decrypt to the bundle"
				mv "$dst.partial" "$dst"
			fi
			printf './bundles/%s.enc\n' "$sha" >> "$work/git.held"
		done < "$work/git.files"
		[ "$unread" = 0 ] || lack "$unread bundles the manifest names are missing or are not the bytes their names say"
		sort -o "$work/git.held" "$work/git.held"
		make_index "$BACKUP_DIR/git" "$work/git.held" "$(previous_index git.index)" "$work/git.index" || fail "the Git index could not be made"
		say "the Git copy holds $git_repos repositories"
	fi
fi
for f in git.listed git.due git.held git.files; do
	rm -f "${work:?}/${f:?}"
done

# 7. The manifest, the checksums, and the move into place.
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
	printf '  "blob_bytes": %s,\n' "$blob_bytes"
	printf '  "git_mode": "%s",\n' "$git_mode"
	printf '  "git_repositories": %s,\n' "$git_repos"
	printf '  "git_carried": %s,\n' "$git_carried"
	printf '  "git_missed": %s,\n' "$git_missed"
	printf '  "git_too_new": %s,\n' "$git_too_new"
	printf '  "git_manifest_written": "%s"\n' "$git_written"
	printf '}\n'
} > "$work/manifest.json"
(cd "$work" && sha256sum -- * > SHA256SUMS.new && mv SHA256SUMS.new SHA256SUMS)
mac_of "$work/SHA256SUMS" > "$work/SHA256SUMS.hmac" || fail "the checksums could not be authenticated"
sync
mv "$work" "$BACKUP_DIR/daily/$stamp"
final="$BACKUP_DIR/daily/$stamp"

# 9. Pruning: only after this set is in place, and never the newest. What is removed is what no kept set names, so a listing that
# fails, or a set that cannot be read, stops all of it: a set that is not seen would lose what it names.
no_prune() {
	finished=1
	record "$outcome" "the set is made and nothing older was removed: $1"
	die "the set $stamp is made, and pruning stopped: $1" 1
}
# all_sets KIND FILE writes the set directories of a kind, newest first, and stops the pruning unless every one can be read.
all_sets() {
	find "$BACKUP_DIR/$1" -mindepth 1 -maxdepth 1 -type d -name '[0-9]*Z' > "$2.unsorted" || no_prune "the $1 sets cannot be listed"
	sort -r "$2.unsorted" > "$2"
	while read -r d; do
		{ [ -r "$d" ] && [ -x "$d" ] && [ -r "$d/manifest.json" ]; } || no_prune "the set $(basename "$d") of $1 cannot be read"
	done < "$2"
	rm -f "${2:?}.unsorted"
}
# Only a complete set of the past takes one of the KEEP places. A set named later than this run (a clock that was wrong) takes none
# and is left for the operator; an incomplete one takes none and goes once it is older than every set that is kept.
prune() { # KIND KEEP
	places=0
	lacking=0
	while read -r d; do
		name=$(basename "$d")
		[ "$(printf '%s' "$name" | tr -d TZ)" -le "$(printf '%s' "$stamp" | tr -d TZ)" ] || continue
		if [ "$places" -ge "$2" ] && [ "$name" != "$stamp" ]; then
			rm -rf "${d:?}"
			say "removed the set $name from $1"
		elif [ "$(json_get "$d/manifest.json" complete)" = true ]; then
			places=$((places + 1))
		else
			lacking=$((lacking + 1))
			if [ "$lacking" -gt "$keep_incomplete" ] && [ "$name" != "$stamp" ]; then
				rm -rf "${d:?}"
				say "removed the incomplete set $name from $1"
			fi
		fi
	done < "$BACKUP_DIR/.sets.$1"
}
# prune_copy DIR INDEX removes the files under DIR that the index INDEX of no kept set names.
prune_copy() {
	kept="$BACKUP_DIR/.kept"
	: > "$kept"
	for kind in daily weekly; do
		all_sets "$kind" "$BACKUP_DIR/.sets.$kind"
		while read -r d; do
			[ ! -f "$d/$2" ] || cut -f1 "$d/$2" >> "$kept" || no_prune "$2 of the set $(basename "$d") cannot be read"
		done < "$BACKUP_DIR/.sets.$kind"
	done
	sort -u "$kept" -o "$kept"
	dir=$1
	(cd "$dir" && find . -type f ! -name '.tmp~*') > "$BACKUP_DIR/.held" || no_prune "the copy in $dir cannot be listed"
	sort "$BACKUP_DIR/.held" | comm -23 - "$kept" > "$BACKUP_DIR/.old"
	while IFS= read -r rel; do
		rm -f "${dir:?}/${rel:?}"
	done < "$BACKUP_DIR/.old"
	rm -f "${kept:?}" "${BACKUP_DIR:?}/.held" "${BACKUP_DIR:?}/.old"
}
# prune_all DAILY WEEKLY keeps that many complete sets of each kind, and removes what no set then names from the copies.
prune_all() {
	# Every set of both kinds is read before anything is removed.
	all_sets daily "$BACKUP_DIR/.sets.daily"
	all_sets weekly "$BACKUP_DIR/.sets.weekly"
	prune daily "$1"
	prune weekly "$2"
	[ -z "${BACKUP_BLOB_DIR:-}" ] || prune_copy "$BACKUP_DIR/blobs/objects" blob.index
	# The Git copy's index names its files under git/, and only they are there.
	prune_copy "$BACKUP_DIR/git" git.index
	rm -f "${BACKUP_DIR:?}/.sets.daily" "${BACKUP_DIR:?}/.sets.weekly"
}

# An incomplete set is pruned after too, or one repository that cannot be bundled would fill the volume with sets until no backup
# could be made. Only incomplete sets go then, and what only they named: the keep counts given are more than any volume holds.
if [ "$complete" != true ]; then
	outcome=incomplete
	prune_all 1000000000 1000000000
	finished=1
	record incomplete "$reason"
	die "the set $stamp is incomplete: $reason" 4
fi
outcome=ok

# 8. The weekly copy.
if [ "$(date -u +%u)" = "$weekly_day" ]; then
	cp -a "$final" "$BACKUP_DIR/weekly/$stamp.partial"
	mv "$BACKUP_DIR/weekly/$stamp.partial" "$BACKUP_DIR/weekly/$stamp"
	say "weekly copy made"
fi

prune_all "$keep_daily" "$keep_weekly"

finished=1
record ok "a set of $entries dump objects and $blob_files blobs"
say "backup $stamp finished"
