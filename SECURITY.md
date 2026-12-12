# Security

**This is an early rebuild. Nothing here is usable yet.** There is no server to run and nothing to
harden. This policy is about the code in this repository and the way it is built. The same text,
with the principles behind it, is on the documentation site ([Security policy](docs/contributing/security.md)).

## Reporting a problem

Please report security problems **privately**, through the private vulnerability reporting of the
host of this repository (the Security tab), rather than in a public issue, a discussion or a pull
request. Say what you found, how to reproduce it, which commit, and what you think an attacker
gains. Do not include real secrets, and do not test against servers you do not own.

What to expect:

- **Acknowledgement** within 3 working days; a **first assessment** (accepted, needs more, or not
  a vulnerability, with the reason) within 10.
- **A fix** for confirmed high and critical problems aimed at within 30 days, lower severities in
  the normal course of work. These are aims for a project run by one maintainer, not promises; if
  one will be missed, you will be told why.
- **Updates** while we work, and notice before anything is published.

### Disclosure

Coordinated disclosure: we ask for a reasonable time to fix a problem before you disclose it, and
no more than 90 days from your report unless we agree a different date together. When a fix is
released, we publish a security advisory (with a CVE where one applies), describing the affected
and fixed versions, and credit you if you want it. If a problem is being actively exploited, we
may publish sooner. Reports made in good faith, within this policy, that avoid harming other
people's data and services, will not be met with legal action.

There is no bug bounty.

## Supported versions

There is no release yet. Only the main branch is supported, and a fix goes into it. Support
questions are in [SUPPORT.md](SUPPORT.md).

## How the code is checked

Every change passes gates that include a scan for reachable known vulnerabilities, a check of
dependency licenses and a scan for secrets in the whole Git history; see
[docs/gates.md](docs/gates.md).
