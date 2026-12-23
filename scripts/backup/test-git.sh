#!/bin/sh
# The Git half of test.sh, which sources it: a directory as the Git server writes one (bundles and a manifest, made here with the
# image's Git; cmd/server's tests hold the server to the same format) with the records of its repositories, backed up, drilled and
# restored, and each way that must fail or say the set is incomplete.
# shellcheck shell=sh disable=SC2154

sh_in 'cat > /work/gitfake.sh' << 'FAKE'
# gitfake.sh OUTDIR AGE_SECONDS: writes OUTDIR/bundles and OUTDIR/manifest.tsv for the organization and repositories below. The
# repository "one" has the branches and the tag of /work/src/one; "two" is empty.
set -eu
out=$1
org=00000000-0000-0000-0000-0000000000f0
one=00000000-0000-0000-0000-0000000000f1
two=00000000-0000-0000-0000-0000000000f2
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
if [ ! -d /work/src/one ]; then
	git init --quiet --initial-branch=main /work/src/one
	git -C /work/src/one commit --quiet --allow-empty -m first
	git -C /work/src/one branch side
	git -C /work/src/one tag v1
fi
mkdir -p "$out/bundles"
git -C /work/src/one bundle create --quiet "$out/bundles/making" --all
sha=$(sha256sum "$out/bundles/making" | cut -c1-64)
mv "$out/bundles/making" "$out/bundles/$sha.bundle"
git -C /work/src/one bundle list-heads "$out/bundles/$sha.bundle" | awk '$2 != "HEAD"' | sort -k2 > /work/heads
n=$(wc -l < /work/heads | tr -d ' ')
{
	printf 'launchway-git-bundles\t1\n'
	printf 'written\t%s\n' "$(date -u -d "@$(($(date +%s) - $2))" +%Y-%m-%dT%H:%M:%SZ)"
	printf 'repo\t%s\t%s\tsha1\tfiles\trefs/heads/main\t%s.bundle\t%s\t%s\t%s\tcurrent\n' $org $one "$sha" "$sha" "$(wc -c < "$out/bundles/$sha.bundle" | tr -d ' ')" "$n"
	while read -r hash ref; do printf 'ref\t%s\t%s\t%s\t%s\n' $org $one "$hash" "$ref"; done < /work/heads
	printf 'repo\t%s\t%s\tsha1\tfiles\trefs/heads/main\t-\t-\t0\t0\tcurrent\n' $org $two
	printf 'end\t2\t%s\t0\t0\n' "$n"
} > "$out/manifest.tsv"
FAKE
fake() { sh_in "rm -rf /work/gitb && sh /work/gitfake.sh /work/gitb ${1:-0}"; }
with_git() { backup "unset BACKUP_GIT; BACKUP_GIT_BUNDLE_DIR=/work/gitb $*"; }
incomplete_for() { # incomplete_for SENTENCE WORDS: the backup exits 4, keeps the set, and says why
	check "$1" sh_in "got=0; $as_job unset BACKUP_GIT; BACKUP_GIT_BUNDLE_DIR=/work/gitb sh /opt/backup/backup.sh || got=\$?; test \$got = 4 && grep -q '$2' /backup/status && grep -q '\"complete\": false' \$(ls -1d /backup/daily/[0-9]*Z | sort | tail -n 1)/manifest.json"
}
org=00000000-0000-0000-0000-0000000000f0
server=00000000-0000-0000-0000-0000000000f9
repository() { # repository ID NAME AGE: the record of a repository of the platform's Git server, made AGE ago
	sql "insert into git.repositories (org_id, id, name, name_key, visibility, default_branch, git_server_id, created_at) values ('$org', '$1', '$2', '$2'::bytea, 'private', 'main', '$server', now() - interval '$3')" app > /dev/null
}
sql "insert into git.servers (org_id, id, name, name_key, run_by, state) values ('$org', '$server', 'platform', 'platform'::bytea, 'platform', 'ready')" app > /dev/null
repository 00000000-0000-0000-0000-0000000000f1 one '1 day'
repository 00000000-0000-0000-0000-0000000000f2 two '1 day'

fake
check "a backup is told where the Git bundles are, or that there is no Git: neither is refused" code 2 backup "unset BACKUP_GIT;"
check "a backup with the Git server's bundles makes a complete set of them" with_git
gitset=$(newest)
check "the set holds the Git manifest and an index of the encrypted bundle, and counts two repositories" sh_in "test -s $gitset/git.manifest.tsv && test \$(wc -l < $gitset/git.index) = 1 && grep -q '\"git_mode\": \"bundles\"' $gitset/manifest.json && grep -q '\"git_repositories\": 2' $gitset/manifest.json"
check "the copy of the bundle is encrypted" sh_in "! head -c 16 /backup/git/bundles/*.enc | grep -q 'git bundle'"
check "the drill passes on a set with Git bundles and counts their repositories" sh_in 'sh /opt/backup/restore-drill.sh > /work/drill.out && grep -q "hold the refs of 1 repositories" /work/drill.out'
sql 'create database gitback' > /dev/null
check "a restore writes the bundles and the manifest as the server wrote them" sh_in "PGDATABASE=gitback sh /opt/backup/restore.sh $gitset --git-bundles-to /work/gitr && cmp /work/gitb/manifest.tsv /work/gitr/manifest.tsv && test \"\$(cd /work/gitb/bundles && sha256sum *.bundle)\" = \"\$(cd /work/gitr/bundles && sha256sum *.bundle)\""
sql 'create database gitback2' > /dev/null
check "a restore refuses a Git directory that holds bundles" code 2 sh_in "PGDATABASE=gitback2 sh /opt/backup/restore.sh $gitset --git-bundles-to /work/gitr"

fake 172800
incomplete_for "a manifest two days old makes the set incomplete: the server's schedule has stopped" "schedule has stopped"
check "the incomplete set still holds the database" sh_in "test -s \$(ls -1d /backup/daily/[0-9]*Z | sort | tail -n 1)/db.dump.enc"
fake
sh_in 'rm /work/gitb/manifest.tsv'
incomplete_for "no manifest at all makes the set incomplete" "no whole bundle manifest"
check "and that set says its Git repositories are missing, not that there is no Git" sh_in "grep -q '\"git_mode\": \"missing\"' \$(ls -1d /backup/daily/[0-9]*Z | sort | tail -n 1)/manifest.json"
fake
sh_in "sed -i '\$d' /work/gitb/manifest.tsv"
incomplete_for "a manifest without its end line is not read" "no whole bundle manifest"
fake
sh_in "sed -i 's/current\$/carried/' /work/gitb/manifest.tsv; sed -i 's/\\(end\\t2\\t[0-9]*\\)\\t0\\t0\$/\\1\\t2\\t0/' /work/gitb/manifest.tsv"
incomplete_for "a repository that holds an older bundle makes the set incomplete" "older bundle"
fake
sh_in "sed -i 's/^end\\(.*\\)\\t0\$/missed\\t$org\\t00000000-0000-0000-0000-0000000000f3\\nend\\1\\t1/' /work/gitb/manifest.tsv"
incomplete_for "a repository that could not be bundled at all makes the set incomplete" "could not be bundled at all"
# Short of space for a new bundle (the manifest says how large it is), the set keeps the database and says what it lacks.
fake
sh_in "rm -f /backup/git/bundles/*.enc; awk -F '\\t' -v OFS='\\t' '\$1 == \"repo\" && \$7 != \"-\" { \$9 = 1000000000000 } { print }' /work/gitb/manifest.tsv > /work/m && cp /work/m /work/gitb/manifest.tsv"
incomplete_for "a volume too short for a new bundle still keeps the dump, in a set that says so" "the new Git bundles needs"
fake
sh_in 'rm /work/gitb/bundles/*.bundle; rm -f /backup/git/bundles/*.enc'
incomplete_for "a bundle the manifest names and the server lacks makes the set incomplete" "missing or are not the bytes"

repository 00000000-0000-0000-0000-0000000000f3 brandnew '1 second'
fake
check "a repository too new for the last run does not make the set incomplete" with_git
check "and the set counts it" sh_in "grep -q '\"git_too_new\": 1' \$(ls -1d /backup/daily/[0-9]*Z | sort | tail -n 1)/manifest.json"
repository 00000000-0000-0000-0000-0000000000f4 forgotten '1 day'
incomplete_for "a repository the database lists and the manifest lacks makes the set incomplete" "leaves out 1 of the repositories"
sql "delete from git.repositories where name in ('brandnew', 'forgotten')" app > /dev/null
check "told there is no Git while the database lists repositories, the set is incomplete" code 4 backup
check "a complete set with Git follows" with_git

# One byte of the bundle the newest set names. The bytes are encrypted, so the byte written may be the one that is there: then another is.
named=/backup/git/$(sh_in "head -n 1 $(newest)/git.index | cut -f1")
check "a byte of a bundle of the copy is changed" sh_in "cp $named /work/enc.good; for c in x y; do printf \$c | dd of=$named bs=1 seek=40 conv=notrunc; if ! cmp -s $named /work/enc.good; then exit 0; fi; done; exit 1"
refuse_for "the drill refuses a bundle of the copy that changed" "missing from the copy or is not the one recorded" sh_in "sh /opt/backup/restore-drill.sh"
sh_in "cp /work/enc.good $named"
check "the drill passes again with the bundle put back" sh_in 'sh /opt/backup/restore-drill.sh'
fake
sh_in "awk -F '\\t' -v OFS='\\t' '\$1 == \"ref\" && \$5 == \"refs/heads/side\" { \$4 = \"0123456789012345678901234567890123456789\" } { print }' /work/gitb/manifest.tsv > /work/m && cp /work/m /work/gitb/manifest.tsv"
check "a set whose manifest lists other refs than its bundle is made" with_git
refuse_for "and the drill refuses it" "refs are not the refs the manifest lists" sh_in 'sh /opt/backup/restore-drill.sh'

# A push makes a new bundle; the old one stays while a kept set names it and goes with the last of them.
before=$(sh_in 'ls /backup/git/bundles | wc -l')
sh_in 'GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com git -C /work/src/one commit --quiet --allow-empty -m second'
fake
check "a backup after a push adds its bundle and keeps the earlier one" sh_in "$as_job unset BACKUP_GIT; BACKUP_GIT_BUNDLE_DIR=/work/gitb sh /opt/backup/backup.sh && test \$(ls /backup/git/bundles | wc -l) = $((before + 1))"
check "a bundle no kept set names is removed with the last set that named it" sh_in "$as_job unset BACKUP_GIT; BACKUP_GIT_BUNDLE_DIR=/work/gitb BACKUP_KEEP_DAILY=1 BACKUP_KEEP_WEEKLY=0 sh /opt/backup/backup.sh && test \$(ls /backup/git/bundles | wc -l) = 1"
check "and the drill passes on what is left" sh_in 'sh /opt/backup/restore-drill.sh'
sql "delete from git.repositories; delete from git.servers" app > /dev/null
