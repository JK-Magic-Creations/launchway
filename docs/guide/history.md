# History, archive and audit

How long finished Flights (runs) are kept, what becomes of them afterwards, how to find an old one, and how the audit log shows that nobody changed it.

## Upgrading: pruning starts off

An installation that already had Flights or audit entries when it was upgraded to this release **removes nothing** until an administrator turns pruning on. A new installation prunes by default. Look first:

```sh
launchway history preview            # how many Sorties and audit entries would go, and when the oldest began
launchway history policy set --pruning on
```

With `archive` left on `auto` and no blob store, nothing is removed either, because there would be no copy; set `archive off` to say that removal without a copy is what you want.

## How long Flights are kept {#how-long-sorties-are-kept}

A finished Flight is kept with its logs, events and test results for **90 days**. Then it is pruned: in small steps, a few at a time, on the server's housekeeping minute, so no step holds the database for long. It works the same on SQLite and PostgreSQL.

An administrator changes the number, and a Repository may keep its Flights **longer** than the installation does, never shorter:

```sh
launchway history policy get
launchway history policy set --run-days 120
launchway history policy set --flight pay-api --run-days 365   # 0 removes the override
```

A Flight is never pruned while any of these holds:

- someone **kept** it (`launchway history keep RUN`, the API's `PUT /api/v1/runs/{id}/keep`, the MCP tool `keep_run`);
- a deployment, a release, a promotion or a roll back (rollback) refers to it;
- a stored artifacts of it is still kept;
- an image, an artifacts (registry) manifest, an infrastructure state version or a work proposal refers to it;
- the audit log has entries about it and it is not archived (it waits until those entries are older than the audit log's oldest kept entry).

A Flight that is protected is looked at again a week later, not every minute. If someone keeps a Flight while it is being pruned, the pruning stops there and what is left of it stays.

### What happens to rows that point at a pruned Flight {#what-happens-to-rows-that-point-at-a-pruned-sortie}

| Rows | What happens |
|---|---|
| steps, logs, events, test results, coverage, findings, SBOMs, inputs, usage, variables, policy evaluations, verifications, explanations, pull-request links, verdicts of policies | removed with the Flight |
| deployments, releases, promotions, rolls back, images, artifacts manifests, infrastructure state versions, work proposals, stored artifacts | the Flight is **protected** while any exists |
| decisions about events, schedule fires, webhook deliveries, push decisions, "re-run of" links, ended artifacts | left as records: they name the Flight by its number and have their own limits |


Test results also have their own, older limit (`tests.max_age_days`); the shorter of the two applies.

## The archive

When a blob store is configured (the database, a directory or S3, the same one artifacts use), each Flight is first written as **one compressed bundle**, then pruned. The bundle holds the Flight as its page shows it, its events (which carry its approvals), what was decided about the events that started it, the test summaries, the audit log entries about it and every log line. A Flight whose logs are more than 512 MiB is not archived, and so is not pruned: a bundle that left lines out would be a copy that lies. The bundle is written as parts end to end (the head, then one part for each step attempt's log), with an index in the database, so reading one step's log reads only that part. Each bundle is read back and its SHA-256 compared before the Flight is removed, and the digest is checked again whenever it is read.

The database keeps a small row for each archived Flight: Repository, number, pipeline file, branch, tag, commit, who started it, status, times, and the bundle's key and SHA-256. That row is what you search; the bundle is read only when you open the Flight.

The setting is `archive`: `auto` (the default: on when a blob store is configured), `on` or `off`.

```sh
launchway history policy set --archive off
launchway history archive list --flight pay-api --branch main --from 2026-01-01
launchway history archive show run_...
launchway history archive logs run_... build --grep "error"
launchway history archive fetch run_... --out run.ndjson      # --raw for the gzip file as stored
```

Several servers may share the database: only one at a time prunes (a PostgreSQL lock), each Flight is claimed before it is removed, and a bundle never overwrites another object. Archived Flights are read at most four at a time.

Repository readers who are not administrators see the audit log entries about an archived Flight only as their IDs and hashes; administrators see them whole, and only they may download the stored file (`raw=1`).

In the web interface the Flight list takes the same filters (branch, tag, started by, commit, pipeline file, dates). The archive itself is reached through the API, the CLI and MCP.

## Searching Flights {#searching-sorties}

The Flight list, `GET /api/v1/runs`, `launchway runs list` and the MCP tool `search_runs` all filter by Repository, status, branch, tag, who started it (`actor`), the start of a commit hash (`commit`), pipeline file and a date range (`from`, `to`). The archive takes the same filters (`GET /api/v1/archive`, `launchway history archive list`, `search_runs` with `include_archived`).

## Searching logs across Flights {#searching-logs-across-sorties}

`GET /api/v1/log-search?q=TEXT` (`launchway history search-logs TEXT`, the MCP tool `search_logs`) looks for a line in the logs of the newest Flights, within bounds you can lower or raise up to a ceiling:

| Bound | Default | Most |
|---|---|---|
| `days` back | 7 | 30 |
| `max_runs` searched | 50 | 200 |
| `max_matches` returned | 200 | 1000 |

Matches stream as they are found, and the last line says whether the search stopped at a bound. It reads only the Repositories the caller may read, so an administrator searches all of them and anyone else only those they can see. The text is two to 200 characters, matched ignoring case.

## the audit log {#the-audit-trail}

Every audit entry stores the hash of the entry before it, and its own hash is made of that and of what the entry says. An entry that is changed, removed or put in the middle breaks the chain from there on.

```sh
launchway audit verify            # names the first entry that does not follow from the one before
launchway audit export --from 2026-01-01 --to 2026-03-31 --out q1.ndjson
```

The export is NDJSON, oldest first, streamed, one entry per line with its `prev_hash` and `hash`. `GET /api/v1/audit/export` and `GET /api/v1/audit/verify` are for administrators.

When a server first starts on this schema, the entries that already exist are chained, in order, from a fixed genesis value. During a rolling update an entry written by an older server has no place in the chain until a newer server chains it, which it does before it writes its own, however late the older server's entry arrives. `verify` counts those as pending, not as a break, and reads the whole trail in one snapshot.

The check proves that the entries it sees are whole and in order. It cannot see entries cut off the end, nor a database whose whole chain was recomputed. `verify` prints the **head** (the last entry's number and hash); write it down somewhere the database does not reach, and compare later, to notice that.

### How long audit entries are kept

Audit entries are kept **400 days** (`--audit-days`, from 30 to 3650). Older entries are removed from the start of the trail, in batches, and the last one removed is kept as the anchor that the first remaining entry must follow, so the chain still verifies. Pruning is off after an upgrade until it is turned on (see above).

## In the web interface

- **Settings, History and archive** (administrators): the days Flights and audit entries are kept, the archive setting, and the pruning switch. **Show what pruning would remove** is the dry run; the button that turns pruning on stays disabled until it has been read.
- **Activity, Flights, Include archived**: archived Flights are listed after the live ones, marked *Archived*, and each opens read-only from its bundle (steps, decisions, the log of a step on request, and the bundle to download).
- **Keep** (and the button that undoes it) is on a finished Flight's page, for anyone who may operate its Repository. A kept Flight is never pruned (`kept` in the Flight's JSON).
- **Activity, Search logs**: the cross-Flight search described above, with the same bounds. The page says when it stopped at one, so a quiet result is not read as "nowhere".
- **Activity, the audit log** (administrators): filters, **Export as NDJSON**, **Verify the chain** with the head shown, and the days entries are kept.

## Defaults at a glance

| Setting | Default | Who changes it |
|---|---|---|
| Flight retention | 90 days | administrator; a Repository may keep longer |
| Archive | auto (on with a blob store) | administrator |
| Audit retention | 400 days | administrator |
| Kept Flights | none | anyone who may operate the Repository |

Changes to the policy and to kept Flights are audited as `history.policy.set` and `run.keep`.
