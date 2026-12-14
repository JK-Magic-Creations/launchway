---
title: "Using Git hosting"
level: how-to
status: next
question: "How will a person host or connect a repository, protect it, review changes and merge them?"
---

# Using Git hosting

**Question.** How will a person host or connect a repository, protect it, review changes and merge them?

Nothing on this page is built. It describes what a person will do once Git hosting and the Git connection exist, so that the pages and operations are built to match it. Names in code spans are the planned spelling.

**Up:** [Git hosting](../concepts/next/git-hosting.md)  
**Down:** [Git hosting architecture](../architecture/git/index.md) · [Using pipelines](pipelines.md)

## Steps for one developer

1. Create a repository in a Project, or connect an outside Git host on the connections page and pick its repositories. A connection's capability matrix shows what that host supports.
2. Sign in from the command line with the credential helper, or add an SSH key. Clone and push.
3. Push a branch and open a pull request from the terminal:

   ```sh
   git push -o pr.create -o pr.title="Add retry" origin add-retry
   ```

   The push prints the pull request's address.
4. Review. Comment on lines, suggest changes, mark files viewed. The pull request names whom it waits on.
5. Merge when the Flight passes. Force push and deletion of the default branch are refused with no setup.

## What an enterprise adds

1. Organization rules: required approvals and roles, owner approval from `.launchway/owners`, required checks, signed commits, linear history, push size and path rules, secret refusal at push; first in evaluate-only mode, then enforced.
2. A merge queue on the default branch.
3. Service accounts, repository-limited tokens with expiry, SSH certificates from the Organization's authority, agent identities.
4. Mirrors to and from other hosts, and bulk import with verification.
5. Audit of reads as well as writes, kept as long as the Organization chooses.

## What the platform refuses

| Refusal | Planned invariant |
|---|---|
| A force push or a deletion of the default branch | [GIT-2, GIT-3](../architecture/git/index.md#invariants) |
| A push to a namespace outside branches and tags, or a moved tag | [GIT-4, GIT-5](../architecture/git/index.md#invariants) |
| A pipeline or agent credential pushing past a rule | [GIT-6](../architecture/git/index.md#invariants) |
| A merge whose head moved since the checks ran | [GIT-21](../architecture/git/review.md#invariants) |
| A credential with no expiry | [GIT-41](../architecture/git/access.md#invariants) |

## Done when

- The repository's branch rules page shows the defaults and any Organization rule.
- A pull request merged with its checks and approvals recorded in the ledger.
