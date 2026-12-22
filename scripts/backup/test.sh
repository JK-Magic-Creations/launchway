#!/bin/sh
# Proves the backup, restore and restore-drill scripts against a real PostgreSQL server holding the platform's real schema, in the
# image the jobs run in (built from deploy/images/backup/Containerfile, so the programs and their versions are the ones that run in
# production). It needs Podman or Docker. Run it from anywhere: `sh scripts/backup/test.sh` (NAME names the container, KEEP=1 keeps
# it). It prints one line per check and exits 1 if any failed.
set -eu
root="$(cd "$(dirname "$0")/../.." && pwd)"
engine=${CONTAINER_ENGINE:-}
if [ -z "$engine" ]; then
	if command -v podman > /dev/null 2>&1; then engine=podman; elif command -v docker > /dev/null 2>&1; then engine=docker; fi
fi
[ -n "$engine" ] || { echo "backup test: needs Podman or Docker" >&2; exit 2; }
name=${NAME:-launchway-backup-test}
image=${name}-image:local
failed=0

cleanup() { "$engine" rm -fiv "$name" > /dev/null 2>&1 || echo "backup test: the container $name could not be removed" >&2; }
[ -n "${KEEP:-}" ] || trap cleanup EXIT
cleanup
"$engine" build -q -t "$image" -f "$root/deploy/images/backup/Containerfile" "$root" > /dev/null
"$engine" run -d --name "$name" --entrypoint '' \
	-e POSTGRES_PASSWORD=unused -e POSTGRES_HOST_AUTH_METHOD=trust --user root "$image" \
	sh -c 'mkdir -p /backup /blobs /work /run/secrets && chown postgres /backup /blobs /work /run/secrets && exec su postgres -c "docker-entrypoint.sh postgres"' > /dev/null

# job runs a command as the job's user, with the settings a job has. The login is the administrator's unless a check says otherwise.
job() {
	"$engine" exec -i -u postgres -e PGHOST=/var/run/postgresql -e PGUSER=postgres -e PGDATABASE=app \
		-e BACKUP_DIR=/backup -e BACKUP_KEY_FILE=/run/secrets/key -e BACKUP_GIT=off \
		-e RESTORE_OWNER_LOGIN=lw_owner -e RESTORE_APP_LOGIN=lw_app -e RESTORE_READ_LOGIN=lw_read -e RESTORE_ERASE_LOGIN=lw_erase \
		-e RESTORE_BACKUP_LOGIN=lw_backup "$name" "$@"
}
sh_in() { job sh -c "$1"; }
sql() { job psql --no-psqlrc --quiet --tuples-only --no-align --set ON_ERROR_STOP=1 --dbname "${2:-postgres}" --command "$1"; }

i=0
until sql 'select 1' > /dev/null 2>&1 && job pg_isready --quiet --host /var/run/postgresql; do
	i=$((i + 1))
	[ "$i" -le 120 ] || { "$engine" logs "$name" >&2; echo "backup test: the server did not come up" >&2; exit 1; }
	sleep 1
done

check() { # check SENTENCE COMMAND...: the command must succeed
	desc=$1
	shift
	if "$@" > "$out" 2>&1; then echo "PASS $desc"; else echo "FAIL $desc"; tail -n 15 "$out"; failed=1; fi
}
refuse() { # refuse SENTENCE COMMAND...: the command must fail
	desc=$1
	shift
	if "$@" > "$out" 2>&1; then echo "FAIL $desc"; tail -n 15 "$out"; failed=1; else echo "PASS $desc"; fi
}
refuse_for() { # refuse_for SENTENCE WORDS COMMAND...: the command must fail, and say WORDS: the reason meant, not some other failure
	desc=$1
	words=$2
	shift 2
	if ! "$@" > "$out" 2>&1 && grep -qF -- "$words" "$out"; then echo "PASS $desc"; else echo "FAIL $desc"; tail -n 15 "$out"; failed=1; fi
}
code() { # code WANT COMMAND...: the command must exit with WANT
	want=$1
	shift
	got=0
	"$@" || got=$?
	echo "exit $got, wanted $want"
	[ "$got" = "$want" ]
}
out=$(mktemp)

# The installation, made the way an administrator makes one: the five logins, the scripts the server prints, and the server's own
# migrations.
sql 'create database app' > /dev/null
sh_in "printf 'a passphrase for the test only, long enough' > /run/secrets/key; chmod 600 /run/secrets/key"
sql 'create role lw_owner login; create role lw_app login; create role lw_read login; create role lw_erase login; create role lw_backup login' > /dev/null
logins='-owner-login lw_owner -app-login lw_app -read-login lw_read -erase-login lw_erase'
sh_in "cd /work && /opt/backup/server database-script $logins -backup-login lw_backup > setup.sql && psql --no-psqlrc --quiet --set ON_ERROR_STOP=1 --dbname app --file setup.sql > /dev/null"
sh_in "printf 'postgres://lw_owner@/app?host=/var/run/postgresql&sslmode=disable' > /work/owner-url; printf 'postgres://lw_app@/app?host=/var/run/postgresql&sslmode=disable' > /work/app-url; chmod 600 /work/owner-url /work/app-url"
check "the server's migrations run on the installation" sh_in "/opt/backup/server migrate -owner-database-url-file /work/owner-url $logins"

# Objects of the blob store, each with the row that says it is live, and two tables written to together.
sh_in "mkdir -p /blobs/objects/org1/log /blobs/objects/org2/source; for n in 1 2 3; do head -c \$((n * 1000)) /dev/urandom > /blobs/objects/org1/log/obj\$n; done; head -c 5000 /dev/urandom > /blobs/objects/org2/source/src1; head -c 10 /dev/zero > /blobs/objects/org1/log/.tmp~inflight"
row() { # row KEY SIZE: the database's record of one object
	sql "insert into kernel.blob_objects (org_id, id, kind_name, store, store_key, size, plain_size, checksum, checksum_alg, part_size, part_count, seal_mode) values ('00000000-0000-0000-0000-00000000000a', gen_random_uuid(), 'log', 'primary', '$1', $2, $2, sha256(''), 'sha256', 0, 1, 'none')" app > /dev/null
}
row org1/log/obj1 1000
row org1/log/obj2 2000
row org1/log/obj3 3000
row org2/source/src1 5000
sql "create table public.pair_a (n int); create table public.pair_b (n int); create table public.held (n int); insert into public.pair_a select generate_series(1, 2000); insert into public.pair_b select generate_series(1, 2000)" app > /dev/null
# Rows that do not compress, more than a pipe and its readers hold: what reads only the start of the dump leaves the decryption cut off,
# which a small dump hides.
sql "create table public.bulk (b bytea); insert into public.bulk select string_agg(sha256(convert_to(g || ':' || i, 'UTF8')), '') from generate_series(1, 64) g, generate_series(1, 2048) i group by g" app > /dev/null

# The backup logs in as the job does: the fifth login, from a libpq service file, so no password is in a command line.
sh_in "printf '[launchway]\nhost=/var/run/postgresql\nuser=lw_backup\ndbname=app\n' > /work/pg_service.conf; chmod 600 /work/pg_service.conf"
as_job='unset PGHOST PGUSER PGDATABASE; export PGSERVICEFILE=/work/pg_service.conf PGSERVICE=launchway BACKUP_BLOB_DIR=/blobs;'
backup() { sh_in "$as_job $* sh /opt/backup/backup.sh"; }
newest() { sh_in 'ls -1d /backup/daily/[0-9]*Z | sort | tail -n 1'; }
sets() { sh_in 'ls -1 /backup/daily | wc -l'; }

check "the backup login, which can only read, makes a set of the whole installation" backup
set1=$(newest)
check "the set holds the dump, the manifest, the authenticated checksums and the blob index" sh_in "cd $set1 && test -s db.dump.enc && test -s manifest.json && test -s SHA256SUMS && test -s SHA256SUMS.hmac && test -s blob.index"
check "the manifest says the set is complete and how many objects and migrations it holds" sh_in "grep -q '\"complete\": true' $set1/manifest.json && grep -q '\"blob_files\": 4' $set1/manifest.json && grep -q '\"schema\": \"[0-9]* migrations' $set1/manifest.json"
check "an in-flight temporary file is not copied" sh_in 'test ! -e /backup/blobs/objects/org1/log/.tmp~inflight'
check "the status says the last backup was good" sh_in "grep -q '^result=ok' /backup/status"
check "plain openssl and pg_restore read the dump with no help from the scripts" sh_in "openssl enc -d -aes-256-cbc -pbkdf2 -iter 200000 -pass file:/run/secrets/key -in $set1/db.dump.enc | { pg_restore -l > /work/toc; cat > /dev/null; } && grep -q 'TABLE public pair_a' /work/toc"
check "the dump is encrypted: a table's name is not in the file" sh_in "! grep -q 'blob_objects' $set1/db.dump.enc"

sh_in 'head -c 700 /dev/urandom > /blobs/objects/org1/log/obj4; rm /blobs/objects/org1/log/obj1'
sql "update kernel.blob_objects set state = 'tombstoned', tombstoned_at = now(), remove_at = now() where store_key = 'org1/log/obj1'" app > /dev/null
row org1/log/obj4 700
check "a second backup succeeds after an object was added and another deleted" backup
set2=$(newest)
check "the copy has the new object and still has the deleted one that a kept set names" sh_in 'test -f /backup/blobs/objects/org1/log/obj4 && test -f /backup/blobs/objects/org1/log/obj1'
check "the second set's index names the new object and not the deleted one" sh_in "grep -q obj4 $set2/blob.index && ! grep -q obj1 $set2/blob.index"
check "the restore drill passes on a good set" sh_in 'sh /opt/backup/restore-drill.sh'
check "the drill leaves its result" sh_in "grep -q '^result=passed' /backup/drill"
refuse_for "the drill refuses a newest set that is too old" "the nightly backup is not running" sh_in 'BACKUP_MAX_AGE_HOURS=0 sh /opt/backup/restore-drill.sh'

# The round trip.
check "a restore refuses a database that has tables" code 2 sh_in "sh /opt/backup/restore.sh $set2"
sql 'create database target' > /dev/null
check "a restore refuses a database another client is connected to" sh_in "
	mkfifo /work/idle && { psql --no-psqlrc --quiet --dbname target < /work/idle > /dev/null & } && exec 8> /work/idle &&
	until [ \"\$(psql --no-psqlrc -Atc \"select count(*) from pg_stat_activity where datname = 'target'\" postgres)\" = 1 ]; do sleep 0.1; done &&
	got=0; PGDATABASE=target sh /opt/backup/restore.sh $set2 || got=\$?; exec 8>&-; wait; rm /work/idle; test \$got = 2"
sh_in 'mkdir -p /work/occupied/objects/x && echo y > /work/occupied/objects/x/y'
check "a restore refuses a blob directory that holds an object, and writes nothing to the database first" sh_in "got=0; PGDATABASE=target sh /opt/backup/restore.sh $set2 --blobs-to /work/occupied || got=\$?; test \$got = 2 && test \$(psql --no-psqlrc -Atc \"select count(*) from pg_tables where schemaname = 'public'\" target) = 0"
# The server's user is another one than the job's, in the job's group: it reads the sets, which is how the blobs it restores are its own.
check "a user of the jobs' group can read a whole set" "$engine" exec -u 10001:70 "$name" sh -c "cd $set2 && sha256sum -c SHA256SUMS > /dev/null && cat /backup/blobs/objects/org2/source/src1 > /dev/null"
check "a restore puts the database and the blobs into empty targets" sh_in "PGDATABASE=target sh /opt/backup/restore.sh $set2 --blobs-to /work/rb"
check "the restored database has the rows the source had" sh_in "test \$(psql --no-psqlrc -Atc 'select count(*) from public.pair_a' target) = 2000 && test \$(psql --no-psqlrc -Atc \"select count(*) from kernel.blob_objects where state = 'live'\" target) = 4"
check "the restored database holds the source's migrations to the letter" sh_in "test \"\$(psql --no-psqlrc -Atc 'select source, version, checksum from kernel.schema_migrations order by 1, 2' app)\" = \"\$(psql --no-psqlrc -Atc 'select source, version, checksum from kernel.schema_migrations order by 1, 2' target)\""
check "the restored blobs are the store's, byte for byte, readable by the server's group" sh_in "for f in org1/log/obj2 org1/log/obj3 org1/log/obj4 org2/source/src1; do cmp /blobs/objects/\$f /work/rb/objects/\$f && test \$(stat -c %a /work/rb/objects/\$f) = 640 || exit 1; done; test ! -e /work/rb/objects/org1/log/obj1"
# The proof that counts: the server itself accepts the restored database, as its application login, and writes to it.
sh_in "printf '{\"keys\": {\"primary\": \"%s\"}}' \$(openssl rand -hex 32) > /work/keyring; chmod 600 /work/keyring; printf 'postgres://lw_app@/target?host=/var/run/postgresql&sslmode=disable' > /work/restored-url; chmod 600 /work/restored-url"
check "the server accepts the restored database as its application login and writes to it" sh_in "/opt/backup/server setup-code -database-url-file /work/restored-url -keyring-file /work/keyring -key-ref primary -public-origin https://launchway.example.com > /dev/null"

# A database written to while the backup runs is one moment in the set. The writer holds a table, the dump waits for it, and only then
# is a row written to each of two tables, in one transaction, and the table let go.
cat > "$out.writer" << 'WRITER'
set -eu
mkfifo /work/writer
psql --no-psqlrc --quiet --set ON_ERROR_STOP=1 --dbname app < /work/writer > /dev/null &
exec 8> /work/writer
echo 'begin; lock table public.held in access exclusive mode;' >&8
export PGSERVICEFILE=/work/pg_service.conf
( unset PGHOST PGUSER PGDATABASE; PGSERVICE=launchway BACKUP_BLOB_DIR=/blobs sh /opt/backup/backup.sh ) 8>&- &
backup=$!
i=0
until [ "$(psql --no-psqlrc -Atc "select count(*) from pg_stat_activity where application_name = 'pg_dump' and wait_event_type = 'Lock'" postgres)" = 1 ]; do
	i=$((i + 1)); [ $i -lt 600 ]; sleep 0.1
done
echo 'insert into public.pair_a values (0); insert into public.pair_b values (0); commit;' >&8
exec 8>&-
wait $backup
rm /work/writer
WRITER
"$engine" cp "$out.writer" "$name:/work/writer.sh" > /dev/null
check "a backup succeeds while the database is written to" sh_in 'sh /work/writer.sh'
sql 'create database moment' > /dev/null
check "the set holds neither half of a transaction committed during the dump" sh_in "PGDATABASE=moment sh /opt/backup/restore.sh \$(ls -1d /backup/daily/[0-9]*Z | sort | tail -n 1) && test \$(psql --no-psqlrc -Atc 'select (select count(*) from public.pair_a) || chr(32) || (select count(*) from public.pair_b)' moment | tr ' ' _) = 2000_2000"

# What goes wrong is loud, and leaves what was good as it was.
before=$(sets)
refuse "a backup of a database that cannot be reached fails" sh_in "BACKUP_BLOB_DIR=/blobs PGDATABASE=nonexistent sh /opt/backup/backup.sh"
check "a failed backup leaves no partial set and removes no older one" sh_in "test \$(ls -1 /backup/daily | wc -l) = $before && ! ls /backup/daily | grep -q partial"
check "the status records the failure and the last good set" sh_in "grep -q '^result=failed' /backup/status && grep -q '^last_set=' /backup/status"
check "too little free space is refused with exit 3 before anything is written" code 3 backup BACKUP_MIN_FREE_MB=999999999
sql 'create database emptydb' > /dev/null
refuse "a backup of a database with nothing in it fails" sh_in "PGDATABASE=emptydb sh /opt/backup/backup.sh"
sh_in "cp /blobs/objects/org1/log/obj2 /work/obj2.good; head -c 11 /dev/urandom > /blobs/objects/org1/log/obj2"
check "an object that changed size since it was copied fails the backup" code 1 backup
sh_in "cp /work/obj2.good /blobs/objects/org1/log/obj2"
check "nothing was removed by those failures" sh_in "test \$(ls -1 /backup/daily | wc -l) = $before && ! ls /backup/daily | grep -q partial"

# A set that lacks what the database lists is kept, says so, and removes nothing.
row org9/log/never-stored 12
before=$(sets)
check "a backup that cannot find a live object exits 4 and removes nothing older" code 4 backup BACKUP_KEEP_DAILY=1
lacking=$(newest)
check "the incomplete set is kept and says why" sh_in "test \$(ls -1 /backup/daily | wc -l) = $((before + 1)) && grep -q '\"complete\": false' $lacking/manifest.json && grep -q '^result=incomplete' /backup/status && grep -q 'not in the blob store' /backup/status"
refuse_for "the drill fails on an incomplete newest set" "says it is incomplete" sh_in 'sh /opt/backup/restore-drill.sh'
sql 'create database partial' > /dev/null
check "a restore refuses an incomplete set unless told to accept it" code 2 sh_in "PGDATABASE=partial sh /opt/backup/restore.sh $lacking"
check "a restore told to accept it restores what the set has" sh_in "PGDATABASE=partial sh /opt/backup/restore.sh $lacking --accept-incomplete"
sql "delete from kernel.blob_objects where store_key = 'org9/log/never-stored'" app > /dev/null
check "a complete backup follows" backup
set2=$(newest)

# A set is refused when anything in it changed, or the passphrase is not the one that made it.
sh_in "cp $set2/db.dump.enc /work/good.enc; printf 'x' | dd of=$set2/db.dump.enc bs=1 seek=100 conv=notrunc 2> /dev/null"
refuse_for "the drill refuses a set whose dump changed" "do not match its checksums" sh_in "sh /opt/backup/restore-drill.sh $set2"
sql 'create database changed' > /dev/null
refuse_for "a restore refuses a set whose dump changed" "do not match its checksums" sh_in "PGDATABASE=changed sh /opt/backup/restore.sh $set2"
sh_in "cp /work/good.enc $set2/db.dump.enc"
sh_in "printf 'a different passphrase, as long as the first' > /work/otherkey; chmod 600 /work/otherkey"
refuse_for "the drill refuses a set made with another passphrase" "not the ones the passphrase made" sh_in 'BACKUP_KEY_FILE=/work/otherkey sh /opt/backup/restore-drill.sh'
sh_in "cp $set2/manifest.json /work/manifest.good; cp $set2/SHA256SUMS /work/sums.good; sed -i 's/\"schema\": \"[^\"]*\"/\"schema\": \"99 migrations, newest 99\"/' $set2/manifest.json; (cd $set2 && sha256sum -- \$(ls | grep -v SHA256SUMS) > SHA256SUMS)"
refuse_for "a set whose manifest and checksums were both rewritten is refused: the HMAC of the sums does not fit" "not the ones the passphrase made" sh_in "PGDATABASE=changed sh /opt/backup/restore.sh $set2"
sh_in "cp /work/manifest.good $set2/manifest.json; cp /work/sums.good $set2/SHA256SUMS"
sh_in "cp /backup/blobs/objects/org2/source/src1 /work/src1; head -c 5000 /dev/urandom > /backup/blobs/objects/org2/source/src1"
refuse_for "the drill refuses a copy of an object that changed though its size did not" "is missing from the copy or is not the one recorded" sh_in "sh /opt/backup/restore-drill.sh $set2"
refuse_for "a restore refuses that copy too" "is not the one the set recorded" sh_in "PGDATABASE=changed sh /opt/backup/restore.sh $set2 --blobs-to /work/rb2"
sh_in "rm /backup/blobs/objects/org2/source/src1"
refuse_for "the drill refuses a set whose object is missing from the copy" "is missing from the copy or is not the one recorded" sh_in "sh /opt/backup/restore-drill.sh $set2"
sh_in "cp /work/src1 /backup/blobs/objects/org2/source/src1"
sql 'drop database changed' > /dev/null
sql 'create database changed' > /dev/null
refuse_for "a restore by a login that is not a superuser is refused" "is not a superuser" sh_in "PGUSER=lw_owner PGDATABASE=changed sh /opt/backup/restore.sh $set2"
check "a restore needs the names of the logins" code 2 sh_in "unset RESTORE_APP_LOGIN; PGDATABASE=changed sh /opt/backup/restore.sh $set2"

# A blob index never leaves the blob store, though its sums and their HMAC are right.
sh_in "cp $set2/blob.index /work/index.good; cp $set2/SHA256SUMS /work/sums.good; cp $set2/SHA256SUMS.hmac /work/hmac.good
	printf 'five\n' > /backup/outside; { printf './../../outside\t5\t%s\n' \$(sha256sum /backup/outside | cut -c1-64); sed 1d /work/index.good; } > $set2/blob.index
	cd $set2 && sha256sum -- \$(ls | grep -v SHA256SUMS) > SHA256SUMS && /opt/backup/server backup-mac -key-file /run/secrets/key -file SHA256SUMS > SHA256SUMS.hmac"
refuse_for "a restore refuses a blob index that names a path outside the store" "names a path outside" sh_in "PGDATABASE=changed sh /opt/backup/restore.sh $set2 --blobs-to /work/rb3"
refuse_for "the drill refuses a blob index that names a path outside the store" "names a path outside" sh_in "sh /opt/backup/restore-drill.sh $set2"
sh_in "cp /work/index.good $set2/blob.index; cp /work/sums.good $set2/SHA256SUMS; cp /work/hmac.good $set2/SHA256SUMS.hmac; rm /backup/outside"
sh_in 'cp -a '"$set2"' /backup/daily/29990101T000000Z'
refuse_for "the drill refuses a newest set that is named in the future" "in the future" sh_in 'sh /opt/backup/restore-drill.sh'
sh_in 'rm -rf /backup/daily/29990101T000000Z'
sh_in 'chmod -R u-w /backup'
check "the drill passes with the volume of the sets read-only" sh_in 'BACKUP_DRILL_RECORD=/work/drill sh /opt/backup/restore-drill.sh && grep -q "^result=passed" /work/drill'
sh_in 'chmod -R u+w /backup'

# Retention.
check "two more backups keeping two daily sets succeed" sh_in "$as_job BACKUP_KEEP_DAILY=2 sh /opt/backup/backup.sh && BACKUP_KEEP_DAILY=2 sh /opt/backup/backup.sh"
check "only two daily sets remain" sh_in "test \$(ls -1 /backup/daily | wc -l) = 2"
check "an object no kept set names is gone from the copy" sh_in 'test ! -e /backup/blobs/objects/org1/log/obj1'
check "the weekly copy is made on the weekly day" sh_in "$as_job BACKUP_WEEKLY_DAY=\$(date -u +%u) sh /opt/backup/backup.sh && test \$(ls -1 /backup/weekly | wc -l) = 1"
check "the drill still passes after all of it" sh_in 'sh /opt/backup/restore-drill.sh'
check "a backup with a keep count of zero keeps its own new set" sh_in "$as_job BACKUP_KEEP_DAILY=0 sh /opt/backup/backup.sh && test \$(ls -1 /backup/daily | wc -l) = 1"

. "$root/scripts/backup/test-guards.sh"

# A big store is listed and compared once, not name by name.
sh_in "mkdir -p /blobs/objects/many && cd /blobs/objects/many && i=0 && while [ \$i -lt 20000 ]; do printf x > o\$i; i=\$((i + 1)); done"
check "the first backup of a store of twenty thousand objects succeeds" backup
check "the next, which compares every object and reads none again, finishes within forty seconds" sh_in "$as_job timeout 40 sh /opt/backup/backup.sh"

. "$root/scripts/backup/test-git.sh"

# A backup stopped by a signal says so and leaves no half-made set.
cat > "$out.signal" << 'SIGNAL'
set -eu
mkfifo /work/writer
psql --no-psqlrc --quiet --dbname app < /work/writer > /dev/null &
exec 8> /work/writer
echo 'begin; lock table public.held in access exclusive mode;' >&8
export PGSERVICEFILE=/work/pg_service.conf
( unset PGHOST PGUSER PGDATABASE; PGSERVICE=launchway exec sh /opt/backup/backup.sh ) 8>&- &
backup=$!
i=0
until [ "$(psql --no-psqlrc -Atc "select count(*) from pg_stat_activity where application_name = 'pg_dump' and wait_event_type = 'Lock'" postgres)" = 1 ]; do
	i=$((i + 1)); [ $i -lt 600 ]; sleep 0.1
done
kill -TERM $backup
echo 'commit;' >&8
exec 8>&-
got=0; wait $backup || got=$?
rm /work/writer
test $got != 0
SIGNAL
"$engine" cp "$out.signal" "$name:/work/signal.sh" > /dev/null
check "a backup stopped by a signal ends in failure" sh_in 'sh /work/signal.sh'
check "it leaves a status that says it failed, and no half-made set" sh_in "grep -q '^result=failed' /backup/status && ! ls /backup/daily | grep -q partial"

# A database whose guard against DDL is gone is not one the drill passes: it is the one setting a restore does not apply again.
sql 'create database bare' > /dev/null
sh_in 'psql --no-psqlrc --quiet --set ON_ERROR_STOP=1 --dbname bare --file /work/setup.sql > /dev/null'
sql 'drop event trigger lw_refuse_ddl; create table public.t (n int)' bare > /dev/null
check "a backup of that database succeeds" sh_in "PGDATABASE=bare sh /opt/backup/backup.sh"
refuse_for "the drill refuses a set whose database has no guard against DDL" "no enabled event trigger" sh_in 'sh /opt/backup/restore-drill.sh'

rm -f "${out:?}" "${out:?}.writer" "${out:?}.signal"
if [ "$failed" = 0 ]; then echo "backup test: every check passed"; else echo "backup test: FAILED" >&2; exit 1; fi
