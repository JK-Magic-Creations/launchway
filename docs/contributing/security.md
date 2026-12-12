# Security policy

**This is an early rebuild. Nothing here is usable yet.** There is no server to run and nothing to harden. This policy is about the code in the repository and the way it is built.

## Reporting a problem

Report security problems privately, using the private vulnerability reporting of the host that holds the repository (the Security tab of the repository). Do not use a public issue, a discussion or a pull request. Say what you found, how to reproduce it, which commit, and what you think an attacker gains. Do not include real secrets, and do not test against servers you do not own.

What to expect:

- An acknowledgement within 3 working days, and a first assessment within 10: accepted, needs more information, or not a vulnerability, with the reason.
- A fix for a confirmed high or critical problem aimed at within 30 days, and lower severities in the normal course of work. These are aims for a project run by one maintainer, not promises. If one will be missed, you will be told why.
- Updates while the work goes on, and notice before anything is published.

## Disclosure

Coordinated disclosure: we ask for a reasonable time to fix a problem before you disclose it, and no more than 90 days from your report unless we agree a different date together. When a fix is released, we publish a security advisory, with a CVE where one applies, describing the affected and fixed versions, and we credit you if you want it. If a problem is being actively exploited, we may publish sooner. Reports made in good faith, within this policy, that avoid harming other people's data and services, will not be met with legal action. There is no bug bounty.

## Supported versions

There is no release yet. Only the main branch is supported, and a fix goes into it. When releases exist, this page will say which receive fixes.

## How the code is checked

Every change passes gates that include a scan for reachable known vulnerabilities in the code and its dependencies, a check of dependency licenses, and a scan for secrets across the whole Git history. See [the gates](../gates.md). The gates and the judge that protects them are described in [Development](../development/index.md).

## Rules that matter for security

The [principles](../start/principles.md) list the rules the existing code follows: every check blocks, a change cannot weaken the checks that judge it, queries are generated, and the database holds the wall between Organizations (in review). No security check is weakened to make a change pass. The [status page](../start/status.md) says what exists.
