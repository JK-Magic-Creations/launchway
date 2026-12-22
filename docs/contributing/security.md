---
title: "Security policy"
level: contributing
status: exists
question: "How do I report a vulnerability?"
---

# Security policy

**Question.** How do I report a vulnerability?

**Up:** [How to contribute](index.md)

This policy covers the code in this repository and the way it is built. There is no released server; only the `main` branch is supported, and a fix goes into it. `SECURITY.md` at the repository root states the same policy.

## Reporting

Report a vulnerability privately, through the private vulnerability reporting of the host of this repository (the Security tab). Do not use a public issue, a discussion or a pull request.

A report states what you found, how to reproduce it, the commit, and what an attacker gains. Do not include real secrets, and do not test against servers you do not own.

| Step | Time |
|---|---|
| Acknowledgement | 3 working days. |
| First assessment: accepted, more information needed, or not a vulnerability, with the reason | 10 working days. |
| Fix of a confirmed high or critical problem | Aimed at within 30 days. A lower severity follows in the normal course of work. |

The fix dates are aims, and reports go to the project's security contact. When a date will be missed, the reporter is told why. The reporter receives updates while the work goes on, and notice before anything is published.

Disclosure is coordinated. The reporter allows time to fix the problem and discloses no later than 90 days after the report, unless both sides agree another date. A problem under active exploitation may be published sooner. When a fix is released, a security advisory is published, with a CVE where one applies. It lists the affected and fixed versions and credits the reporter on request.

A report made in good faith, within this policy, that avoids harm to other people's data and services meets no legal action. There is no bug bounty.

## What is in scope

| In scope | Where it is described |
|---|---|
| The code in this repository: the kernel, the commands, the scripts and the gate tools. | [Security architecture](../architecture/security.md) |
| A way past the Organization wall, the database logins, the job queue's leases or the API's checks. | [Security model](../concepts/security-model.md) |
| A way past the judge, a protected path or a gate, so that a change passes without the checks of `main`. | [Gates](../gates.md) |
| A secret, a vulnerable dependency or a license problem that the `secrets`, `vulncheck` and `licenses` gates exist to refuse. | [Build and check](../development/build-and-check.md) |

The [security architecture](../architecture/security.md) lists the limits that are known and stated: the network of a judge run is not restricted, and Git repositories on disk are not encrypted by the platform. The Station does not restrict a step's network. On Kubernetes the chart's network policy does by default, where the cluster enforces it; for container steps it is the deployment's to limit. A report that restates a known limit is accepted as a report and answered with the page that states it.
