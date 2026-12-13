---
title: "Web security: architecture"
level: architecture
status: in-development
branch: web0
question: "What can code in the page do, and which headers must the server send with it?"
---

# Web security: architecture

**Question.** What can code in the page do, and which headers must the server send with it?

**Up:** [Web application](../../concepts/web-app.md)  
**Down:** [Web application](index.md) · [Web gates](../../development/gates/web-gates.md)

## Problem and scope

A page that runs code from another origin, or inline code, can be made to act as the person who opened it. The application is built so that a strict policy holds: code, styles and images from its own origin only, no inline code, no eval, no frames, and calls only to its own origin.

In scope: the content security policy, the other security headers, the caching rules, and how the build and the browser gate hold them. Out of scope: authentication and authorization, which are the server's.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| WEB-S1 | The policy's `default-src` is `'none'`, and every source of every directive is `'self'` or `'none'`: no other origin, no `unsafe-inline`, no `unsafe-eval`. | gate `web-build` | its policy fixtures |
| WEB-S2 | `index.html` has no inline script, inline style or event attribute, and no source map ships. | gate `web-build` | fixture `build/inline-script` |
| WEB-S3 | Served with the policy, no page reports a violation, a request to another origin or a failed request. | gate `web-e2e` | fixtures `e2e/inline-script`, `e2e/other-origin` |
| WEB-S4 | The application loads no font, script or style from a third party; fonts are the system's. | gate `web-build` (only `'self'` sources), `web-e2e` (no other origin) | as above |
| WEB-S5 | Every request to the server goes to the page's origin, sends cookies only there, never follows a redirect and is never cached. | `web/src/api/http.ts` | `web/src/api/http.test.ts` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| The headers | `web/security-headers.json` | The policy, the other headers and the caching rules, defined once. |
| The build | `web/vite.config.ts` | No source maps, no inline assets, no module preload helper inlined. |
| The test server | `web/gates/serve.ts` | Sends exactly these headers in the browser gate. |

## Mechanism

The server that serves the application must send these headers with every file of it.

| Header | Value |
|---|---|
| `Content-Security-Policy` | `default-src 'none'; script-src 'self'; style-src 'self'; style-src-attr 'none'; img-src 'self'; font-src 'none'; connect-src 'self'; manifest-src 'none'; worker-src 'none'; frame-src 'none'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'; object-src 'none'; require-trusted-types-for 'script'; trusted-types 'none'` |
| `X-Content-Type-Options` | `nosniff` |
| `Referrer-Policy` | `no-referrer` |
| `X-Frame-Options` | `DENY` |
| `Cross-Origin-Opener-Policy` | `same-origin` |
| `Cross-Origin-Resource-Policy` | `same-origin` |
| `Permissions-Policy` | `camera=(), microphone=(), geolocation=(), payment=(), usb=(), publickey-credentials-get=(self), publickey-credentials-create=(self)` |
| `Strict-Transport-Security` | `max-age=31536000; includeSubDomains` |

| File | `Cache-Control` |
|---|---|
| `index.html`, and any address that is not a file (the application answers it) | `no-cache` |
| `assets/`, whose names carry a hash of their content | `public, max-age=31536000, immutable` |
| any other file | `no-cache` |

Trusted Types are required and no policy is allowed, so no code of the page can turn a string into HTML or script. The application writes no HTML from strings.

## Failure modes

| Situation | What happens |
|---|---|
| A change adds an inline script, a style attribute or another origin | `web-build` or `web-e2e` fails. |
| A package injects a style or script at run time | The policy refuses it, the browser reports a violation, and `web-e2e` fails. |

## Trade-offs

**No inline style, not even from the framework.**
Rejected: `'unsafe-inline'` for styles, or hashes of inline styles.
Why: every style is a class in a style sheet of the same origin.
Cost: a part that would set a style from a value has to use a class instead.

**System fonts.**
Rejected: fonts from a font service, or bundled font files.
Why: no third-party origin, and nothing to download first.
Cost: the type looks slightly different on each system.

## Verification

`web-build` judges the policy file and the built page; `web-e2e` serves the built application with these headers and fails on any violation the browser reports.

## Known limits

- The server of the repository does not serve the application yet. The headers are sent only by the test server of the browser gate; the part that composes the server must send them.
- `Strict-Transport-Security` only takes effect over HTTPS.
