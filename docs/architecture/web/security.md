---
title: "Web security: architecture"
level: architecture
status: exists
question: "What can code in the page do, and which headers must the server send with it?"
---

# Web security: architecture

**Question.** What can code in the page do, and which headers must the server send with it?

**Up:** [Web application](../../concepts/web-app.md)  
**Down:** [Web application](index.md) · [Web gates](../../development/gates/web-gates.md)

## Problem and scope

A page that runs code from another origin, or inline code, can be made to act as the person who opened it. The application is built so that a strict policy holds: code, styles and images from its own origin only, no inline code, no eval, no frames, and calls only to its own origin.

In scope: the content security policy, the other security headers, the caching rules, how the build and the browser gate hold them, and what the page does with the operator's session, the host code and the path back after sign-in. Out of scope: deciding who is signed in and what they may do, which is the server's ([Operator access](../access/index.md)).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| WEB-S1 | The policy's `default-src` is `'none'`, and every source of every directive is `'self'` or `'none'`: no other origin, no `unsafe-inline`, no `unsafe-eval`. | gate `web-build` | its policy fixtures |
| WEB-S2 | `index.html` has no inline script, inline style or event attribute, and no source map ships. | gate `web-build` | fixture `build/inline-script` |
| WEB-S3 | Served with the policy, no page reports a violation, a request to another origin or a failed request. | gate `web-e2e` | fixtures `e2e/inline-script`, `e2e/other-origin` |
| WEB-S4 | The application loads no font, script or style from a third party. The one font it ships is its own file, with the SHA-256 and under the size limit in `web/gates/font.json`. | gate `web-build` (only `'self'` sources; one named font file with those bytes), `web-e2e` (no other origin) | as above, and the font fixtures of `web-build`: another name, a changed file, a second font, a font over the limit |
| WEB-S5 | Every request to the server goes to the page's origin, sends cookies only there, never follows a redirect and is never cached. | `web/src/api/http.ts` | `web/src/api/http.test.ts` |
| WEB-S6 | The page holds no secret of the session: the session and the ceremony are cookies the server marks `HttpOnly`, and the page never writes a token, a host code or a passkey's answer to the address, the browser's storage, the console or an error. | `web/src/access/`, `web/src/kit/SecretField.tsx` (the code is never in the markup), `web/src/pages/Setup.tsx`; lint rule against the console | `web/src/kit/kit.test.tsx`, `web/src/pages/signin.test.tsx`, gate `web-e2e` |
| WEB-S7 | Every change sent with the session carries `X-Launchway-CSRF: 1`, as the contract declares. The browser adds `Origin` and `Sec-Fetch-Site`, which the server also checks. | `csrf` in `web/src/access/operatorCall.ts` | `web/src/access/access.test.ts`; the test server refuses, with the server's 401, a change without it, from another origin, or that the browser marks as not same-origin |
| WEB-S8 | The path back after sign-in cannot leave the origin: it must start with one slash, hold no backslash, whitespace or control character, resolve to the page's own origin, and not be the sign-in or first-run page. | `returnPath` in `web/src/access/returnPath.ts` | `web/src/access/returnPath.test.ts` (hostile values), gate `web-e2e` |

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
| `Content-Security-Policy` | `default-src 'none'; script-src 'self'; style-src 'self'; style-src-attr 'none'; img-src 'self'; font-src 'self'; connect-src 'self'; manifest-src 'none'; worker-src 'none'; frame-src 'none'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'; object-src 'none'; require-trusted-types-for 'script'; trusted-types 'none'` |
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

Trusted Types are required and no policy is allowed, so no code of the page can turn a string into HTML or script. The application writes no HTML from strings: a title, detail or id from the server is shown as text.

The `Permissions-Policy` lets this origin, and no frame, ask for passkeys. A passkey is bound to the server's relying party, so a copy of the page on another address cannot use it.

## Failure modes

| Situation | What happens |
|---|---|
| A change adds an inline script, a style attribute or another origin | `web-build` or `web-e2e` fails. |
| A package injects a style or script at run time | The policy refuses it, the browser reports a violation, and `web-e2e` fails. |
| A link to sign-in carries `next=https://another.example/` or `next=//another.example` | The path is dropped; after sign-in the page goes to the account. |
| A page on another site posts to the server with the session cookie | The browser does not send `X-Launchway-CSRF` across sites without the server's leave, and the server refuses the change. |

## Trade-offs

**No inline style, not even from the framework.**
Rejected: `'unsafe-inline'` for styles, or hashes of inline styles.
Why: every style is a class in a style sheet of the same origin.
Cost: a part that would set a style from a value has to use a class instead.

**One font file of our own, for titles only.**
Rejected: a font service, a font file for every text, or no font file at all.
Why: titles carry the look of the product, and must look the same on every system. The file is a cut of Cantarell Extra Bold under 9 KB, kept in this repository with its license, its origin and the command that made it (`web/src/kit/fonts/README.md`). Nothing comes from a third party. All other text is the system's face, so a page can be read before the font arrives, and a stand-in of the same width keeps a title from moving when it does.
Cost: one more request on the first visit, and `font-src` is `'self'` in place of `'none'`. The policy still refuses a font from another origin or from a `data:` address, and `web-build` refuses any font file but this one.

## Verification

`web-build` judges the policy file and the built page; `web-e2e` serves the built application with these headers and fails on any violation the browser reports. The server reads the same file at start (`-web-headers-file`) and refuses one that allows any source but the page's own origin; its tests (`cmd/server/web_test.go`, and the end-to-end test that starts the built program) fail when a header it sends differs from the file.

## Known limits

- The browser gate runs where there is no database, so it serves the application from its test server, which keeps to the server's rules for files; the server itself is checked against the same file by its own tests.
- `Strict-Transport-Security` only takes effect over HTTPS.
