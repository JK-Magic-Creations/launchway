# Webhooks on outside hosts

When a Repository keeps its code on [another Git host](outside-host.md), the host should tell Launchway when something
happens, so a push or a pull request starts work in seconds instead of at the next poll. Launchway makes that webhook
itself, with the connection's service account, so no one copies an address and a secret into the host's settings by
hand. Polling never goes away: it is the fallback and the source of truth, and a webhook only makes it quick.

## What Launchway does

| When | What |
| --- | --- |
| A Repository is attached to a repository | Makes the repository's webhook with the least events the triggers read: push, tag, pull request, review, comment and release (each host's own names for them), with a secret made for this repository alone, sealed under the root key |
| Right after | Asks the host for a test delivery. The first delivery that proves itself with the secret turns the status to **working**; a host with no test delivery is proved by its first real one |
| Every 90 days | Changes the hook's secret on the host and here. A delivery signed with the old secret in that moment is refused and polling covers it |
| Every hour | Makes the hook of a repository that has none, retries (after six hours) one that could not be made, and removes the hooks of repositories no Repository uses |
| The last Repository of a repository is detached | Removes the hook from the host. If the host cannot be reached, the hook is kept as an orphan and removal is retried |

Each hook's address names the hook (`...?hook=ID`); the name is not a secret. A delivery is checked against that hook's
secret and no other, in constant time, and a repeat is dropped.

## The status

A repository's webhook is one of:

- **working**: a signed delivery has arrived. Launchway hears of changes through it, and still polls slowly.
- **waiting**: made on the host, nothing has arrived yet. Launchway polls until one does.
- **polling**: it could not be made, and the reason is shown: the server does not know its public address
  (`forge.public_url`), it has no encryption root key to keep the secret, the host kind has no API for webhooks (AWS
  CodeCommit sends changes through its own notification service; a plain Git address has no API at all), or the token
  is not allowed to administer webhooks on the repository (the host's own words are shown, without the token).
- **orphan**: the Repository is gone and the hook is still on the host; removal is being retried.

In the web interface the status is on the Repository's **Code host** page (with **Make the webhook again** and **Re-key**, for administrators) and on **Settings, Git hosts**, which lists every repository of a connection.

```sh
launchway repos outside show payments        # the Flight, with its webhook's status
launchway repos host webhooks github-prod    # every repository of a connection
launchway repos outside webhook payments     # make it again, after fixing the cause
launchway repos outside webhook payments --rekey   # change its secret now
```

The same status is in `GET /api/v1/projects/{name}/outside` (`webhook`), `GET /api/v1/outside-hosts/{name}/webhooks`,
and the tools `get_project_outside`, `list_outside_host_webhooks` and `setup_project_outside_webhook`.

## What the token needs

Webhook administration on the repository: for GitHub, the repository webhooks permission (fine-grained token) or the
`admin:repo_hook` scope; GitLab, the Maintainer role with the `api` scope; Gitea and Forgejo, write access to the
repository's settings; Bitbucket Cloud, the webhook permission; Bitbucket Data Center, repository admin; Azure DevOps,
the Service Hooks (read, write and manage) scope. Without it the Repository stays on polling with the host's refusal as the
reason.

## Where this has been tested

Each host's calls are tested against a fake of that host, which follows the documented API and refuses what it does not
allow. None has yet been run against a real host: the live test is written and skipped until a narrow token on a
throwaway repository is provided (see [What each outside host can do](outside-host-matrix.md) for what is verified live).
