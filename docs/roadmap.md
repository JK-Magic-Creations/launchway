# Roadmap

<Status s="built" />

This roadmap is short on purpose. It lists what is being built now and what comes next, and it grows as each part lands. It has no dates. The earlier version of Launchway had many more features; they are being rebuilt on this foundation, and none is meant to be lost.

## Now

The kernel parts that are being built and reviewed:

| Part | Badge | What it will give you |
|---|---|---|
| Data layer | Built | A database layer that refuses unsafe logins and unchecked migrations. |
| Tenancy | In review | The wall between Organizations, enforced in the database. |
| Expression language | In review | One language for conditions and values, checked when saved. |
| Job queue | In review | Background work that survives a restart and is fair between Organizations. |
| Code-hosting screens | Being built | The first screens of the web interface, against preview data. |

After those, still in this stage: blob storage, the API framework and the web screens.

## Next

<span class="chip planned">Next</span> **Git hosting with pull requests on a real server**, as the first usable module. It is the first stage at which a person can do real work: repositories, code browsing, pull requests with reviews, and branch rules enforced on the server.

Nothing beyond this is listed here until it is being built.
