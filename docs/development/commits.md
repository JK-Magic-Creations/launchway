# Commit conventions

<Status s="built" />

- One idea per commit, with a plain message that says what changed and why.
- Small commits. A reviewer reads each one.
- Run `make check` before you commit. It must pass with no findings.
- Never commit a secret. The history is scanned for them on every branch.
- A commit by an automated assistant ends with a line naming it as a co-author.
- Never edit a merged migration. Add a new one.
