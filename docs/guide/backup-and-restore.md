---
title: "Back up and restore"
level: how-to
status: exists
question: "How do I keep an installation's data safe, prove a backup can be read, and restore one?"
---

# Back up and restore

**Question.** How do I keep an installation's data safe, prove a backup can be read, and restore one?

**Up:** [Guides](index.md)

A backup is a **set**: an encrypted dump of the database, a copy of the blob store and of the Git repositories taken after the dump, and a manifest and checksums that say what is in it. A set is moved into place only once it is written and checked. A weekly **restore drill** restores the newest set into a throwaway server and checks what came back, because a backup nobody has restored is a hope.

## What is kept, and what is not

| Part | Kept in a set | Notes |
|---|---|---|
| The database | Yes | A `pg_dump` in custom format, encrypted as it is written, so the plain dump never lands on a disk. |
| The blob store | Yes, when it is a directory or volume | The store never rewrites an object, so each backup copies only what is new and records an index of the objects the set needs. An object is deleted from the copy only when no kept set names it. |
| The encryption of the blob copy | None by the backup | The objects are copied as the store holds them. What the server sealed stays sealed; anything it stored as it is, is readable by whoever reads the volume of the sets. Keep that volume on storage that is encrypted. |
| The blob store, when it is a bucket | No | A bucket is yours to replicate and version. A restore needs the bucket as it was when the dump was taken. The manifest says the blob store was external. |
| The Git repositories | Yes, as bundles | The Git server writes a bundle of every ref of every repository, checked, and a manifest of them; the job encrypts and keeps them. A bundle does not hold where a ref pointed before, nor objects no ref reaches. |
| The keyring and the cursor key | No | They are secrets you made. Keep your own copy of them where the cluster is not. A restored database that has lost its keyring cannot open what it sealed. Keep every key the keyring has ever held, not only the newest. |

Two things about what a set holds. **Erasure takes effect on backups only after retention:** the Organization keys a set holds are wrapped, but every set holds them, so a key you erased stays recoverable from the sets that still hold it until the keep counts have removed them. **The backup login reads every database it may connect to** on a shared server. Give the platform a dedicated PostgreSQL server, or revoke `CONNECT` from `PUBLIC` on the other databases so the login's own grant is the only way in.

## Changing the root key

Follow this order. Another order can stop running servers: a server that does not hold the new key cannot open a key that was moved to it, and it finds out within five minutes.

1. Add the new key to the keyring, beside the old one. Keep `-key-ref` as it is.
2. Restart every server, so that each holds both keys.
3. Run `server rewrap-keys` with `-key-ref` naming the new key, once for each cell (`-cell`).
4. Restart every server with `-key-ref` naming the new key.
5. Run `server rewrap-keys` again. It moves what a server still on the old `-key-ref` made in the meantime. Run it until it says that no key had to be moved and that the old key may leave the keyring.
6. Only then take the old key out of the keyring, and restart the servers.

**A backup made before the change opens only with the old key.** Keep that key, away from the servers, until the last such backup has expired. To restore one, put the old key back into the keyring beside the new one and follow the same order.

## How the Git repositories are kept

The disk of the Git server belongs to one process, so that process writes what is backed up: every `-git-bundle-every` (6 hours), a [Git bundle](https://git-scm.com/docs/git-bundle) of each repository that changed, verified by Git, and a manifest that lists every repository with every ref and the object it names. A push is not held up: Git reads the refs once, and a ref is moved only after its objects are there, so a bundle of a repository that is being pushed to is whole and the manifest says exactly what it holds. The chart gives the bundles a volume of their own, which the Git pod writes and the backup job reads.

**A set holds the repositories as the last run saw them**, which is up to the interval older than the database in it. What was pushed after that run is not in the set. A repository made less than two hours before the run (`BACKUP_GIT_BUNDLE_MARGIN_MINUTES`) need not be in it; the set's manifest counts those (`git_too_new`).

## Before you start

- A volume for the sets, on other storage than the database and the blobs. The chart makes one when you do not name a claim. One volume in the same cluster is **not an off-site copy**: copy the sets, `blobs` and `git` somewhere that a lost cluster does not take with it.
- A passphrase for the backups, in a Secret you make: one line of 32 to 1000 printable ASCII characters. `openssl rand -hex 32 > backup-key` makes one. Keep a second copy where the cluster is not: a set that nobody can decrypt is no backup.
- A database login for the job: a fifth login, besides the four of the installation. It reads every table and sees every row of the tables the wall guards (`BYPASSRLS`, which `pg_dump` needs on a table whose policy is forced even on its owner), and it can write nothing. As the database's administrator, make the login (`CREATE ROLE backup_reader LOGIN PASSWORD '...'`), then run the script that the server prints for it, which gives it the right to connect, read all data and bypass the wall, and nothing more:

```sh
server database-script -owner-login OWNER -app-login APP -read-login READ -erase-login ERASE -backup-login backup_reader
```

  The printout holds the two scripts of the four logins and then `backup.sql`. On an installation that is already set up, run `backup.sql` alone, as the database's administrator on the platform's database:

```sh
server database-script -owner-login OWNER -app-login APP -read-login READ -erase-login ERASE -backup-login backup_reader |
  awk '/^-- [a-z]+\.sql$/ { keep = ($2 == "backup.sql") } keep' |
  psql --set ON_ERROR_STOP=1 --dbname launchway
```

  Without `BYPASSRLS` the dump of a walled table fails, and the backup says so instead of keeping a set with rows missing.
- The job reads that login from a PostgreSQL service file, so no password is in a command line. Put this in a Secret under the key `pg_service.conf`:

```ini
[launchway]
host=db.example.com
port=5432
dbname=launchway
user=backup_reader
password=the-password-above
sslmode=verify-full
```

## Steps

1. Build the image of the jobs from `deploy/images/backup/Containerfile`, scan it, push it to your registry and name it by digest in `images.backup`.
2. Name the two Secrets in the chart's values and turn the jobs on:

```yaml
images:
  backup: registry.example.com/launchway/backup:v1@sha256:…
secrets:
  backupKey: {name: launchway-backup, key: backup-key}
  backupDatabase: {name: launchway-backup, key: pg_service.conf}
backup:
  enabled: true
```

3. The backup runs nightly and the drill weekly. Both are schedules in the values (`backup.schedule`, `backup.drill.schedule`). The backup keeps seven daily sets and five weekly ones unless you change `backup.keepDaily` and `backup.keepWeekly`.
Turning the backup on gives the Git pod its second volume, so that pod restarts once. The first set made before the first run of the bundles has finished is incomplete and says so.
4. Watch the two jobs. A failed backup job and a failed drill job are the alerts: the backup refuses to start when the volume is short of space (exit status 3), and it never prunes anything when it fails. `status` on the volume says the last result and the last good set; `drill` says the last drill's result.

## A set that is incomplete

The database names every object the blob store should hold. When an object it calls live is not in the store, or has another size there, or the Git manifest is missing, not whole, over a day old, lacks a repository the database lists, or says a repository could not be bundled, the backup keeps the set, because the rest of it is worth keeping, writes `"complete": false` in its manifest and `result=incomplete` with the reason in `status`, makes no weekly copy and exits with status 4. It takes none of the keep places and removes no complete set; of incomplete sets the newest three are kept (`BACKUP_KEEP_INCOMPLETE`), so a fault that lasts does not fill the volume. A volume too short for the new blobs or bundles makes such a set too, with the database in it. The drill fails on such a set, and `restore.sh` refuses it unless you give `--accept-incomplete`.

## Verify a set by hand

A set can be read without any program of Launchway. With the passphrase in a file:

```sh
openssl enc -d -aes-256-cbc -pbkdf2 -iter 200000 -pass file:KEYFILE -in db.dump.enc | pg_restore --list
```

The encryption is OpenSSL's `aes-256-cbc` with a key derived from the passphrase by PBKDF2 and a random salt. `SHA256SUMS` in the set holds the checksum of every file, and `SHA256SUMS.hmac` holds an HMAC of that file keyed from the passphrase by a separate derivation, so a set whose files and sums were both rewritten without the passphrase is refused. The HMAC is made by `server backup-mac`, which reads the passphrase from its file, so no key is in a command line. The checksums alone would catch accidents, not tampering. `manifest.json` holds the dump's own checksum, the number of migrations and the newest one, and what the blob copy holds.

## Restore a set

In a cluster the chart denies traffic by default, and a pod reaches the database only when a policy selects it. Give the restore pod the labels of the backup job, so that the backup's policy covers it (put your release's name for `RELEASE`; the database you restore into must be one that `networkPolicy.egress.database` names):

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: restore
  labels:
    app.kubernetes.io/name: launchway
    app.kubernetes.io/instance: RELEASE
    app.kubernetes.io/component: backup
spec:
  restartPolicy: Never
  automountServiceAccountToken: false
  securityContext: {runAsNonRoot: true, runAsUser: 10001, runAsGroup: 10001, fsGroup: 10001, fsGroupChangePolicy: OnRootMismatch, seccompProfile: {type: RuntimeDefault}}
  containers:
    - name: restore
      image: registry.example.com/launchway/backup:v1@sha256:…
      # The key must be a file only its owner reads, which a mounted Secret is not.
      command: [sh, -c, "install -m 0600 /secret/backup-key /keys/backup-key && sleep 86400"]
      env:
        - {name: BACKUP_DIR, value: /backup}
        - {name: BACKUP_KEY_FILE, value: /keys/backup-key}
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
      volumeMounts:
        - {name: backup, mountPath: /backup, readOnly: true}
        - {name: secret, mountPath: /secret, readOnly: true}
        - {name: keys, mountPath: /keys}
        - {name: restored, mountPath: /restored}
  volumes:
    - name: backup
      persistentVolumeClaim: {claimName: RELEASE-launchway-backup, readOnly: true}
    - name: secret
      secret: {secretName: launchway-backup}
    - name: keys
      emptyDir: {medium: Memory, sizeLimit: 1Mi}
    - name: restored
      persistentVolumeClaim: {claimName: the-new-blob-claim}
```

Open a shell in it (`kubectl exec -it restore -- sh`), and give the superuser's password without putting it in a command line: `read -rs PGPASSWORD; export PGPASSWORD`.

1. Make an empty database on a PostgreSQL server of the same major release, and a **superuser** login to restore with: the event trigger that guards the database against schema changes can be owned only by one, and the script refuses any other login. Stop the servers that use the target first: `restore.sh` refuses a database that has tables or that another client is connected to, and a blob directory that holds an object, and it has no option to write over either.
2. Run the script from the image, as the user and group the server runs as (10001 in the chart) so that the server can read the restored blobs, with `BACKUP_DIR`, `BACKUP_KEY_FILE`, the PostgreSQL connection settings of the superuser and the volume of the sets:

```sh
sh /opt/backup/restore.sh /backup/daily/SET --blobs-to /restored/blobs
```

   Set `RESTORE_OWNER_LOGIN`, `RESTORE_APP_LOGIN`, `RESTORE_READ_LOGIN` and `RESTORE_ERASE_LOGIN` to the names of the four logins (and `RESTORE_BACKUP_LOGIN` when you use one). The script checks the set's checksums and their HMAC, creates those roles and the roles the dump names that the server lacks (without a login), restores in one transaction that stops at the first error, then applies the database's settings the dump does not carry (who may connect, each login's limits, the guard against schema changes) by running the server program in the image, and puts the blobs the set names into the empty directory. A blob index that names a path outside the store is refused. Each restored blob is compared with the SHA-256 the set recorded. A role the restore makes cannot log in. As the database's administrator, give each of the four logins (and the backup login) the right and a password, with `\password` in `psql` or:

```sql
ALTER ROLE app_login LOGIN PASSWORD 'a-new-password';
```
   **If the script fails after `pg_restore` has committed** (at the settings, the blobs or the bundles), the targets are half restored and the script will not write over them. Drop the database and make it again, empty the blob and bundle directories, and start over.
3. Make the Git disk. Add `--git-bundles-to /restored/bundles` to the command of step 2 (or run it in that step), then, with the Git server stopped and an empty volume for its disk, run the server program of the Git server's image on that volume:

```sh
server git-restore -git-root /var/lib/launchway/git/root -git-bundle-dir /restored/bundles
```

   Give the pod that runs this, and the one of step 4, the `securityContext` of the restore pod above, with `fsGroupChangePolicy: OnRootMismatch`. Without that line Kubernetes opens every directory of the volume to the group each time it is mounted, and step 4 refuses the disk ("the storage root has mode 0770, want 0700"). If that has happened, run `find /var/lib/launchway/git/root -type d -exec chmod 0700 {} +` on the volume and go on with step 4.

   It makes each repository as the server makes any, sets its refs and `HEAD`, and compares them with the manifest. A repository the manifest calls missed is named and not restored.

   A repository that cannot be restored does not stop the others. The command ends with an error that names each one. Put right what stopped it and run the same command again: it leaves the repositories it has restored, makes again one that it was stopped in before it set any ref, and finishes. One it was stopped in partway through the refs is refused, as below. It moves no repository that is on the disk unless its bundle is there to replace it, and a copy it does move aside is kept under `.removed`, in a directory of that day, which the failure names. A repository it finds with the manifest's refs and did not write down is kept only when it is whole: it has no `shallow` file and `git fsck` finds no error in it. Old history that `git fsck` calls an error, such as a malformed old commit, makes a repository not whole too: it is made again from its bundle and the copy that was there is kept under `.removed`, or, when the bundle cannot replace it, it is left in place and named as a failure. It does this only on a disk where a restore is not finished; after a restore that succeeded, the disk takes no other. Until it has finished, `storage-adopt` and the server refuse the disk.

   What to do about each failure:

   - **The disk is full.** Give the volume more room and run the command again.
   - **A bundle is missing or damaged** (`the bundle's bytes are not the ones the manifest recorded`, or no such file). Put the file the error is about back into `/restored/bundles/bundles`: unpack the set's bundles again into an empty directory (`--git-bundles-to`, step 2), or take the file of the same name from another set, and run the command again. The manifest names the file of each repository.
   - **A repository on the disk is refused or cannot be read** (`holds other refs than the manifest names`, `not as the server made it`, or an error of Git about that repository), as a power cut, or a run that was killed while it set the refs of one, can leave it. The repository is `repositories/ORGANIZATION/XX/REPOSITORY.git` under the root, where `XX` is a directory of two characters; the error gives both ids. Move that directory off the volume (keep it: it may hold commits the backup does not), then run the command again, which makes the repository from its bundle:

     ```sh
     find /var/lib/launchway/git/root/repositories/ORGANIZATION -name 'REPOSITORY.git'
     mv THE_DIRECTORY_FOUND /somewhere/off/the/volume/
     ```
   - **A repository cannot be restored at all**, because no set holds a good bundle of it. Give the restore up:

     ```sh
     server git-restore -git-root /var/lib/launchway/git/root -give-up
     ```

     It first names every repository that is on the disk and is not as it was restored (never restored, or changed, emptied or unreadable since), and gives the restore up only once it has said them. Each is served as it is, which may be empty, so move away the directory of any you do not want served, as above. A repository the database lists that is not on the disk then keeps the server from serving until you purge it (step 5). After giving up, the disk takes no further restore: to try again, start with an empty volume.

4. Tell the database that this disk is its own. A restored disk carries no mark of the installation and the server refuses to start on it until you do:

```sh
server storage-adopt -owner-database-url-file FILE -owner-login OWNER -git-root /var/lib/launchway/git/root -trust-database -i-have-verified "restored from the backup of SET"
```

5. Start the server against the restored database, the restored blob directory and the restored Git disk, with the keyring and cursor key you kept. A repository the database lists that the set did not hold (one made after the last run of the bundles) makes the Git server refuse to serve and name the count; restore a newer set, or purge those repositories.

## What the drill checks

The drill starts a PostgreSQL server of its own inside the job, with no route to your database, and restores the newest set into it. It fails when the newest set is older than `backup.drill.maxAgeHours` (the nightly backup has stopped), when the dump does not decrypt to the bytes the backup recorded, when the restore does not run clean, when the restored database has fewer tables than the dump lists or a different count of applied migrations than the manifest, when the set says it is incomplete, when an object of the set's blob index is missing from the copy or does not have the size and SHA-256 recorded, when the restored database calls an object live that the set does not hold, when the newest set is named for a time well ahead of the clock, when a Git bundle of the set does not decrypt, verify or unpack, or does not hold the refs the manifest lists, or the restored database lists a repository the set does not hold, and when the restored database is open to everyone, lacks a login's settings, or lacks the guard against schema changes. It reads the volume of the sets and never writes to it.

Two things to know about where the drill runs. **It writes the decrypted database to the node's disk:** its scratch server lives in the pod's `emptyDir` (`backup.drill.scratchSize`), removed when the drill ends. Run it on nodes whose disks are encrypted (`backup.nodeSelector`). And **its record goes with its pod:** the `drill` file is in that same scratch space, so the lasting result is the Job's status and log. Alert on a failed Job, and keep the logs.

## What can go wrong

| Symptom | Cause |
|---|---|
| The backup job exits with status 3 | The volume is short of space. Nothing older was touched. Grow the volume or lower the keep counts. |
| The backup job exits with status 4 | The set is incomplete: the database lists objects the blob store does not hold. `status` says how many. Find them before the older complete sets age out. |
| The backup says a table cannot be dumped | The login lacks `BYPASSRLS`. |
| The drill says a set is stale | The nightly job has not finished a set within the allowed age. Read the last backup job's log. |
| The set is incomplete because of the Git manifest | Read `git_bundles` on the probe port of the Git pod: the schedule has stopped, or a repository cannot be bundled. A bundle that the copy holds and that fails the drill is removed from `git/bundles` by hand, and the next backup copies it again. |
| The copy of an object differs in size from the store's | The blob store rewrote an object it must never rewrite. The backup refuses to copy over it. |
| The restore says the database is not empty | It never restores on top of data. Make an empty database. |

The scripts are in `scripts/backup`, and `make backup-test` runs them against a real PostgreSQL server in the image the jobs use.
