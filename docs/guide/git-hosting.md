---
title: "Using Git hosting"
level: how-to
status: next
question: "How will a person create or connect a repository, push, review and merge?"
---

# Using Git hosting

::: warning Planned
Git hosting is not built yet. This guide is the worked example Git hosting is designed against. Every command and option below is the **planned spelling**, and every result is written as what you will see once it ships. Follow the [roadmap](../roadmap.md) for progress.
:::

## Goal

Create a repository (or connect one on an outside Git host), push a branch, open a [pull request](../glossary.md#pull-request) from the terminal, review it and merge it.

## Before you start

- An Organization and a [Project](../glossary.md#project) in it, with a role that may create repositories.
- Git on your machine, and either an SSH key or the credential helper.
- For an outside host: a connection on the connections page. The outside host stays the source of truth.

## What happens when you push

```mermaid
%% alt: A push is connected, authenticated and authorized, admitted under limits, received into quarantine, judged against every rule in one call, stored and verified, then committed in one transaction with the ledger entry; only then is it acknowledged and the after-commit work runs.
flowchart LR
  A["connect, authenticate,<br/>authorize"] --> R["admit under limits,<br/>receive into quarantine"]
  R --> J["judge every ref update:<br/>protection, rules,<br/>signatures, secret scan"]
  J -- "a rule refuses" --> X["refused: nothing<br/>changes; refusal<br/>recorded"]
  J --> T["store the pack, then one<br/>transaction: refs and<br/>ledger entry"]
  T --> K["acknowledge; then<br/>webhooks, pull requests,<br/>Flights"]
```

*Figure: a push is acknowledged only after its refs and its ledger entry are committed together.*

## Steps

1. **Create or connect a repository.** Create one in a Project, or pick repositories from a connected outside host. A connection's capability list shows what that host supports.

   The Git server makes a new repository just after you ask for it, usually within two seconds. Until then its `storage` is `preparing`: the page shows **Being made** and moves on by itself, and `launchway git create-repository` waits up to 30 seconds (`--no-wait` does not). A program reads the repository again until `storage` is `ready`.

   **Bring one over from another host.** On your own machine:

   ```sh
   launchway git import git@old-host.example:team/payments.git payments
   ```

   You should see the number of refs, that both sides have the same names and ids, and the default branch. It reads the source with your own Git, so your SSH key or credential helper signs you in there; do not put a token in the address. Every ref is written, the old host's pull request refs too, except those under `refs/launchway/`, which only a Launchway server writes: it lists those. An agent's token writes branches, tags and notes only, and the import then names the refs that are missing. It says when the source stores large files with Git LFS, which are not carried yet, so keep the source then. Issues, pull requests and settings of the old host are not part of the repository and are not carried. If it stops, run it again: it goes on from what is written, moves branches forward when the source has moved, and keeps a default branch you chose here.

   The command runs on Linux only for now. Git has no terminal in it, so for an SSH source connect to the host once with `ssh` first to accept its key, and load a key that has a passphrase into your agent (`ssh-add`). The copy goes into your cache folder (`XDG_CACHE_HOME`, or `~/.cache`), which needs at least 1 GiB free and more than the repository's size.

   One push may be 2 GiB on the server unless its administrator set another limit, and 100 MB through a proxy such as Cloudflare. The command writes the default branch in parts when it must, older commits first, and the other refs in groups. When one commit with what it brings is more than a push may be, push that branch to the repository's SSH address yourself, which passes no such proxy, and run the command again.

2. **Clone and push.** The clone address is the Organization and the repository:

   ```sh
   git clone https://launchway.example/acme/payments.git
   cd payments
   git switch -c add-retry
   # edit, commit
   ```

   **Over SSH.** Add your public key first. Create one if you have none (`ssh-keygen -t ed25519`), then add the contents of the `.pub` file under your account's SSH keys (a name for the computer, and the key). The page shows the key's fingerprint, which is what `ssh-keygen -lf ~/.ssh/id_ed25519.pub` prints. Then clone with:

   ```sh
   git clone git@launchway.example:acme/payments.git
   ```

   The first time you connect, your computer shows the server's host key fingerprint and asks whether to trust it. Compare it with the fingerprint your administrator publishes before you answer yes. Keys of DSA type and RSA keys shorter than 3072 bits are refused, and `ssh git@launchway.example` prints a greeting and no shell: the server runs only Git.

   To change a few files without a clone, write what to change in a file and send it; the pipeline page saves the same way:

   ```sh
   cat > change.json <<'JSON'
   {"branch": "main", "new_branch": "add-retry", "base": "<the commit you read>", "title": "Add retry",
    "changes": [{"action": "update", "path": "retry.txt", "text": "3\n"}], "pull_request": {"target_branch": "main"}}
   JSON
   launchway git commit-files payments --body change.json
   ```

   You should see the commit and the number of the pull request. The commit names you by an id and an address that takes no mail. That name stays in the history of the repository for good, also after you leave.

   **Branches, tags and files without a clone.** Each of these is a push: the same permission, rules, record and pipelines apply.

   ```sh
   echo '{"name": "release-2", "from": "main"}' > branch.json
   launchway git create-branch payments --body branch.json
   echo '{"name": "v2.0.0", "from": "release-2", "message": "Second release"}' > tag.json
   launchway git create-tag payments --body tag.json
   launchway git upload-file payments --branch main --path docs/runbook.pdf --in runbook.pdf
   launchway git download-archive payments --ref v2.0.0 --format zip --out payments.zip
   ```

   `rename-branch`, `delete-branch` and `delete-tag` complete the set; a deletion answers the commit the name was at, so that it can be made again. The default branch is not deleted or renamed, and the two names of a rename come to at most 255 bytes together.

   An uploaded file is at most 16 MiB, and one upload is one commit. A file that is there already is replaced only with `--replace true`. A larger file is pushed with a Git client; large file storage is not built yet.

   An archive holds at most 512 MiB of files before compression, unless the administrator sets another bound, and is made within five minutes and sent within five more; clone a larger repository. An Organization makes or downloads one archive at a time, the server two, and a Git server makes one at a time: another is told to try again. A ref that holds a file of more than 32 MiB which Git keeps as a change to another version (or as the base of one) is not archived, since that takes more memory than a download is given, and nor is one of more than 500,000 files and folders or with more than 64 MiB of paths; clone the repository instead.

   An upload must keep arriving at about 50 KiB a second, and an Organization has two uploads of 16 MiB in progress at once: another is told to try again.

   An agent over the MCP server makes branches and tags with the same operations. It has no tool that sends or saves raw bytes: it commits a file with the commit operation (`content_base64` for a file that is not text), which takes about 700 KiB in one call, and it reads files one at a time instead of downloading an archive.

3. **Open a pull request from the terminal** with push options:

   ```sh
   git push -o pr.create -o pr.title="Add retry" origin add-retry
   ```

   You should see the push print the pull request's address.

4. **Review.** Comment on lines, suggest changes and mark files viewed. The pull request names whom it waits on.

5. **Merge** when its Flight passes and its approvals are in.

   You should see the merge, its checks and its approvals as entries in the Organization's ledger.

## What you should see

- The repository's branch rules page shows the defaults (force push and deletion of the default branch refused) and any Organization rule.
- The pull request shows its checks, approvals and merge, each recorded.

## What can go wrong

| Symptom | Cause | Fix |
|---|---|---|
| A force push to the default branch is refused. | The default branch refuses force pushes and deletion with no setup. | Push a new commit instead ([GIT-2, GIT-3](../architecture/git/index.md#invariants)). |
| A push to the default branch is refused, and the words name maintainers and Owners. | Your role is Developer, or you push with a deploy key. | Push another branch and open a pull request, or ask an Owner to open the default branch of this repository ([the default branch](../architecture/git/transport.md#the-default-branch)). |
| A push of a ref under `refs/launchway/` is refused. | That namespace is the server's own: it alone writes there. | Push another name. The rest of the push is written; with `--atomic` the whole push is refused with a sentence that says so. |
| An agent's push of a name that is no branch, tag or note is refused. | Agents write `refs/heads/`, `refs/tags/` and `refs/notes/` only. | Push a branch ([GIT-4](../architecture/git/index.md#invariants)). |
| "This repository has reached its size limit." | The server holds repositories to `-git-max-repository-mib`. | Ask an administrator to raise the limit. Deleting branches or tags does not free room yet: what they held is kept, because pull requests and runs may still name it. |
| "This Organization holds as many repositories as it may." | The setting `repositories_max` (10,000 unless changed). A minute allows `repositories_per_minute` new ones (60). | Remove a repository, or raise the setting. |
| "This repository is archived and takes no pushes." | The repository is archived: it can be read and cloned, not written. | Take it out of the archive, then push. A push that is running when the repository is archived is stopped within a few seconds. |
| A tag push is refused. | Tags cannot be moved once pushed. | Push a new tag ([GIT-4, GIT-5](../architecture/git/index.md#invariants)). |
| A pipeline or agent push is refused by a rule. | Automated credentials cannot push past a rule. | Open a pull request ([GIT-6](../architecture/git/index.md#invariants)). |
| Merge is refused although checks passed. | The head moved after the checks ran. | Let the checks run on the new head ([GIT-21](../architecture/git/review.md#invariants)). |
| A clone or push answers "This repository is not on the Git server". | It is still being made, or its making failed. | Read the repository: `storage` says which, and `storage_detail` why. For `failed`, press **Try again** or run `launchway git prepare-repository NAME`. |
| A new token cannot be created. | Every credential must have an expiry. | Set one ([GIT-41](../architecture/git/access.md#invariants)). |

## Remove a secret from the history

1. Change the secret first: make the old one useless where it is used. Do this even if the rest is not finished.
2. Rewrite the commits that hold it, and force push each branch and tag that has them. A rule of the branch may refuse the force push until it is changed.
3. Run `git ls-remote origin` and read every ref, not only branches and tags: another ref may still hold the old commit.
4. Treat the secret as known. The old commit can still be fetched by its full id for as long as its objects are on the server's disk, and in this release the server never removes objects.

## What an enterprise adds

Organization rules (required approvals and roles, owner approval from `.launchway/owners`, required checks, signed commits, linear history, push size and path rules, secret refusal at push), each first in evaluate-only mode and then enforced; a merge queue; service accounts, repository-limited tokens, SSH certificates and agent identities; mirrors and bulk import with verification; audit of reads as well as writes.

## Next

- [Git hosting](../concepts/next/git-hosting.md): what Git hosting guarantees.
- [Git hosting architecture](../architecture/git/index.md), [Pull requests and review](../architecture/git/review.md), [Git access and integration](../architecture/git/access.md).
- [Using pipelines](pipelines.md): run a Flight on every push.
