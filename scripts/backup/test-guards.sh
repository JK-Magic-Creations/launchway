#!/bin/sh
# Sourced by test.sh after the retention checks: each way a restore, a backup or a drill must refuse or survive something that
# went wrong, one section for each.
# shellcheck shell=sh disable=SC2154

# A restore writes the database it looked at, however libpq came by its name.
sql 'create database named' > /dev/null
sh_in "printf '[r]\ndbname=named\n' > /work/restore_service.conf"
check "a restore told its database by a service file checks and writes that one, and no other" sh_in "unset PGDATABASE; PGSERVICEFILE=/work/restore_service.conf PGSERVICE=r sh /opt/backup/restore.sh $(newest) && test \$(psql --no-psqlrc -Atc \"select to_regclass('kernel.schema_migrations') is not null\" named) = t && test \$(psql --no-psqlrc -Atc \"select to_regclass('kernel.schema_migrations') is null\" postgres) = t"

# What a killed run left goes before the free space is measured, and a failure that cannot be recorded still leaves no half-made set.
sh_in 'mkdir -p /backup/daily/20000101T000000Z.partial && echo x > /backup/daily/20000101T000000Z.partial/db.dump.enc'
check "a backup refused for want of space has already removed what a killed run left" sh_in "got=0; $as_job BACKUP_MIN_FREE_MB=999999999 sh /opt/backup/backup.sh || got=\$?; test \$got = 3 && ! ls /backup/daily | grep -q partial"
sh_in "mkdir /backup/status.new; printf '[launchway]\nhost=/var/run/postgresql\nuser=lw_backup\ndbname=nonexistent\n' > /work/gone.conf; chmod 600 /work/gone.conf"
refuse "a backup whose status cannot be written fails" sh_in "$as_job export PGSERVICEFILE=/work/gone.conf; sh /opt/backup/backup.sh"
check "and it leaves no half-made set" sh_in '! ls /backup/daily | grep -q partial'
sh_in 'rmdir /backup/status.new'

check "the guide says how a restored login is let in" grep -qF 'LOGIN PASSWORD' "$root/docs/guide/backup-and-restore.md"

# The sums of an earlier set are reused only while that set is whole: one that changed on the volume is not carried forward.
check "a backup to tamper with succeeds" backup
tampered=$(newest)
sh_in "sed -i 's|^\(./org2/source/src1\t[0-9]*\t\).*|\10000000000000000000000000000000000000000000000000000000000000000|' $tampered/blob.index && grep -q 00000000000000000000 $tampered/blob.index"
check "the next backup succeeds" backup
check "and it reads the object again and records its true sum" sh_in "grep org2/source/src1 $(newest)/blob.index | grep -qF \$(sha256sum /blobs/objects/org2/source/src1 | cut -c1-64)"
sh_in "rm -rf $tampered"

sql "create database ascii template template0 encoding 'SQL_ASCII' locale 'C'" > /dev/null
refuse_for "a restore refuses a database that is not UTF8" "not UTF8" sh_in "PGDATABASE=ascii sh /opt/backup/restore.sh $(newest)"

check "a backup to copy under another name succeeds" backup
renamed=/backup/daily/$(sh_in "date -u -d \"@\$((\$(date +%s) + 30))\" +%Y%m%dT%H%M%SZ")
sh_in "cp -a $(newest) $renamed"
refuse_for "the drill refuses a set that was given a fresher name than its manifest's" "its manifest says" sh_in 'sh /opt/backup/restore-drill.sh'
sh_in "rm -rf $renamed"

# The passphrase is one printable line of 32 or more characters, for openssl and for the server's HMAC alike.
badkey() { # badkey SENTENCE PRINTF-ARGUMENT
	sh_in "printf '$2' > /work/badkey; chmod 600 /work/badkey"
	check "$1" sh_in "got=0; BACKUP_KEY_FILE=/work/badkey sh /opt/backup/restore-drill.sh || got=\$?; test \$got = 2"
	refuse "and the server makes no HMAC with it" sh_in "/opt/backup/server backup-mac -key-file /work/badkey -file $(newest)/SHA256SUMS"
}
badkey "a passphrase of 31 characters is refused" 'abcdefghijabcdefghijabcdefghija'
badkey "a passphrase of two lines is refused" 'abcdefghijabcdefghijabcdefghijab\nsecond'
badkey "a passphrase with a byte that does not print is refused" 'abcdefghijabcdefghijabcdefghijab\001'

# A set that cannot be read stops the pruning: it would otherwise lose the objects only it names.
check "a backup before the unreadable set succeeds" backup
sh_in "cp -a $(newest) /backup/weekly/20000102T000000Z && chmod 000 /backup/weekly/20000102T000000Z"
count=$(sets)
check "a backup that cannot read a kept set makes its set, removes nothing and fails" sh_in "got=0; $as_job BACKUP_KEEP_DAILY=1 sh /opt/backup/backup.sh || got=\$?; test \$got = 1 && test \$(ls -1 /backup/daily | wc -l) = $((count + 1)) && grep -q 'nothing older was removed' /backup/status"
sh_in 'chmod 700 /backup/weekly/20000102T000000Z && rm -rf /backup/weekly/20000102T000000Z'

# Only complete sets of the past take the places the keep counts give.
check "a complete set to be kept is made" backup
kept=$(newest)
row org9/log/never-stored 12
check "an incomplete set follows it" code 4 backup
sql "delete from kernel.blob_objects where store_key = 'org9/log/never-stored'" app > /dev/null
sh_in "cp -a $kept /backup/daily/29990101T000000Z"
check "a backup keeping two sets succeeds" backup BACKUP_KEEP_DAILY=2
check "neither the incomplete set nor the future one took the place of the complete set" sh_in "test -d $kept && test -d /backup/daily/29990101T000000Z"
sh_in 'rm -rf /backup/daily/29990101T000000Z'

check "the backup login may hold only a few connections" sh_in "test \$(psql --no-psqlrc -Atc \"select rolconnlimit from pg_roles where rolname = 'lw_backup'\" postgres) = 4"

# The guide: what an operator is told that the scripts cannot do for them, and the command it gives for an installation already set up.
guide="$root/docs/guide/backup-and-restore.md"
says() { check "the guide says: $1" grep -qF -- "$2" "$guide"; }
says "the blob copy is not encrypted by the backup" 'None by the backup'
says "one volume is no off-site copy" 'not an off-site copy'
says "the drill writes the decrypted database to disk" "writes the decrypted database to the node's disk"
says "the drill's record goes with its pod" 'record goes with its pod'
says "both targets are dropped after a failure past the commit" "fails after \`pg_restore\` has committed"
says "a restore pod the network rules allow" 'app.kubernetes.io/component: backup'
alone=$(grep -F "keep = (\$2 == \"backup.sql\")" "$guide" | sed 's/ |$//')
check "the guide's command takes backup.sql alone from the printout, and it runs on an installation already set up" sh_in "/opt/backup/server database-script $logins -backup-login lw_backup | $alone > /work/backup-only.sql && grep -q 'BYPASSRLS' /work/backup-only.sql && ! grep -q 'event_trigger\\|EVENT TRIGGER' /work/backup-only.sql && psql --no-psqlrc --quiet --set ON_ERROR_STOP=1 --dbname app --file /work/backup-only.sql"

# Incomplete sets do not pile up, and pruning them never takes the newest complete set.
check "a complete set precedes a run of incomplete ones" backup
whole=$(newest)
row org9/log/never-stored 12
for n in 1 2 3 4 5; do
	check "incomplete backup $n of five is made" code 4 backup BACKUP_KEEP_DAILY=0
done
check "of the incomplete sets only the newest three are left" sh_in "test \$(grep -l '\"complete\": false' /backup/daily/*/manifest.json | wc -l) = 3"
check "the newest complete set is still there" sh_in "test -f $whole/db.dump.enc && test -f $whole/manifest.json"
sql "delete from kernel.blob_objects where store_key = 'org9/log/never-stored'" app > /dev/null

# Short of space for what is new, the night's dump is kept in an incomplete set. (The file size limit is a guard of this test: a
# program that copied the sparse object anyway would be stopped there and not fill the volume.)
sh_in 'truncate -s 1000000000000 /blobs/objects/org1/log/huge'
check "a volume too short for a new blob still keeps the dump, in a set that says so" sh_in "ulimit -f 200000; got=0; $as_job sh /opt/backup/backup.sh || got=\$?; set=\$(ls -1d /backup/daily/[0-9]*Z | sort | tail -n 1); test \$got = 4 && test -s \$set/db.dump.enc && grep -q '\"complete\": false' \$set/manifest.json && grep -q 'the new blobs needs' /backup/status && test ! -e /backup/blobs/objects/org1/log/huge"
sh_in 'rm /blobs/objects/org1/log/huge'
