---
title: "Web security: architecture"
level: architecture
status: in-development
branch: web-gates
question: "What can code in the page do, and what can the terminal do?"
---

# Web security: architecture

**Question.** What can code in the page do, and what can the terminal do?

**Up:** [Web application](../../concepts/web-app.md)  
**Down:** [Web structure](../../internals/web/structure.md) · [Web gates](../../development/gates/web-gates.md)

## Problem and scope

The web application shows text it did not write: names from repositories, output of pipelines, reports that pipelines make, and a terminal into a running workload. Any of that can carry markup or script. The security model has one aim: code that arrives as data cannot run in the page and cannot read the page's storage, and the terminal cannot reach the network.

The model has three documents and one rule for each.

| Document | Origin and policy | What it may do |
|---|---|---|
| The page | Same origin, policy `main` | Run its own scripts and styles, and connect to its own origin |
| The terminal frame | Opaque origin, policy `terminal`, sandbox `allow-scripts` | Run its own script, draw a terminal, talk through one message channel |
| A report frame | Opaque origin, policy `reports`, sandbox with scripts, popups, modals and downloads | Run a document a pipeline produced, with no access to the page |

**In scope.** The policy file `quality/web/csp.json`, the build and security gates `scripts/web/build.mjs` and `scripts/web/security.mjs`, the one place HTML is made from text (`src/kit/SafeHtml.tsx`), the terminal (`src/terminal`, `src/pages/apps/TerminalFrame.tsx`, `terminal-frame.html`), and the report frame (`src/pages/RunReports.tsx`).

**Out of scope.** Authentication, sessions and the cookie rules belong to the server and the identity part. The page sends the header `X-Launchway-CSRF: 1` on every request that is not a `GET`, and no server checks it. No server of the product sends `csp.json`; the preview server of the browser gates does.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| SEC-1 | The `main` policy sets `script-src` and `style-src` to `'self'` exactly, `style-src-attr` to `'none'`, requires Trusted Types for scripts, and names only the policy `launchway-html`; of `main` and `terminal`, only `terminal` has `'unsafe-inline'`, and neither has `'unsafe-eval'`; the `reports` policy sets no script or default source and is not checked for them | `scripts/web/build.mjs` | gate `web-build` |
| SEC-2 | `index.html` has no inline script, `<style>`, `style=` attribute, event attribute, `<base>` or `meta http-equiv`, and loads only same-origin files | `scripts/web/build.mjs` | gate `web-build` |
| SEC-3 | No built file names a host that is not an example name or in `network-allow.json`; no source map or local path is in the build | `scripts/web/build.mjs` | gate `web-build` |
| SEC-4 | HTML and code are made from text in one file, `src/kit/SafeHtml.tsx`, at most 2 sites; no other file uses `dangerouslySetInnerHTML`, `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `createContextualFragment`, `srcdoc`, `eval`, `new Function`, `document.write` or a string timer | `scripts/web/security.mjs` | gate `web-security` |
| SEC-5 | Text that becomes HTML passes an allow-list of elements and attributes, loses every script, handler, `style` and `srcdoc`, keeps only relative, `http`, `https` and (for links) `mailto` addresses, and keeps an `id` only under the prefix `c-` | `cleanHtml` in `SafeHtml.tsx` | `src/kit/SafeHtml.test.tsx`: "removes what can run or load, with what is inside it", "removes addresses that are not relative, http(s) or (for a link) mailto", "keeps an id only under the prefix, so id=location, id=root or id=documentElement cannot clobber a name" |
| SEC-6 | Only `TerminalFrame.tsx` and the report frame in `RunReports.tsx` embed a document; the terminal's iframe has `sandbox="allow-scripts"` exactly and `src` equal to `csp.json` `terminal.path`; the report iframe's sandbox equals `reports.sandbox`, never has `allow-same-origin` together with `allow-scripts`, and has no `srcdoc` | `scripts/web/security.mjs` | gate `web-security`; `src/pages/apps/TerminalFrame.test.tsx`: `"is an iframe sandboxed to scripts only, with the frame document and a name"` |
| SEC-7 | The terminal frame has exactly one relaxed document: `style-src 'self' 'unsafe-inline'`, `connect-src 'none'`, `script-src 'self'`, `frame-ancestors 'self'` and sandbox `allow-scripts` | `scripts/web/build.mjs` | gate `web-build` |
| SEC-8 | The terminal library is reachable from the frame's entry only, not from any script of `index.html` | `scripts/web/build.mjs` | gate `web-build` |
| SEC-9 | The frame takes the end of a message channel (a `MessagePort`) from its parent window only, once, and only with exactly one; messages that do not have the exact keys and types of the contract are dropped; a terminal message that is not on the channel is ignored | `src/terminal/link.ts`, `src/terminal/protocol.ts` | `src/terminal/protocol.test.ts`: "is taken only from the parent window"; `src/terminal/link.test.ts`: "opens the emulator on the first configuration only and writes what waited" and the other tests of that file |
| SEC-10 | The application posts to no window except the one hand-over of the channel end, and answers input only when the terminal is not watch-only | `src/pages/apps/TerminalFrame.tsx` | `TerminalFrame.test.tsx`: "passes on typed input and the size, and drops input of a watch-only terminal" and the other tests of that file |
| SEC-11 | A running page raises no policy violation: every route of `web/e2e/routes.mjs`, except the Learn routes when the documentation is not built, in both themes, with normal and hostile data, is loaded and the `securitypolicyviolation` event of every document and frame fails the gate | `scripts/web/e2e.mjs`, `scripts/web/a11y.mjs` | gates `web-e2e` and `web-accessibility` |
| SEC-12 | The terminal frame runs with an opaque origin, no storage, no cookies and no network: `window.origin` is `null`, a `fetch` is refused, and a plain `postMessage` to the frame draws nothing | `scripts/web/e2e.mjs`, section 4 | gate `web-e2e` |
| SEC-13 | The advisory snapshot is at most 30 days old and matches the lock file; every license is on the permitted list; an install runs no package script (`--ignore-scripts`), and a package that carries one fails the install unless `install-scripts.json` lists it with a reason | `scripts/web/security.mjs`, `scripts/web/install.mjs` | gate `web-security`, `scripts/web/advisories.test.mjs` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| Policy file | `quality/web/csp.json` | The three policies, the sandbox of two frames, the reasons |
| Build gate | `scripts/web/build.mjs` | Reads the built files and the policy; refuses what breaks SEC-1 to SEC-3, SEC-7, SEC-8 |
| Security gate | `scripts/web/security.mjs` | Source scan for sinks and frames; advisories, licenses, policy names |
| Safe HTML | `src/kit/SafeHtml.tsx` | `SvgInner`, `cleanHtml`, `TrustedHtml`, the Trusted Types policy `launchway-html` |
| Terminal protocol | `src/terminal/protocol.ts` | The two message families, their parsers, the limits |
| Frame side | `src/terminal/frame.ts`, `link.ts`, `terminal-frame.html` | Takes the channel end, draws output, reports input and size |
| Application side | `src/pages/apps/TerminalFrame.tsx` | Makes the channel, hands over one end, forwards input |
| Report frame | `src/pages/RunReports.tsx` | Embeds a report document with `referrerPolicy="no-referrer"` and `loading="lazy"` |
| Allow lists | `quality/web/network-allow.json`, `unsafe-html.json`, `install-scripts.json` | Reviewed exceptions, each with a reason |

```mermaid
%% alt: The page connects to its own origin and embeds two frames of opaque origin; the terminal frame cannot connect anywhere and the report frame has no access to the page.
flowchart LR
  U["page: policy main"] -- "connect-src 'self'" --> S["server"]
  U -- "iframe sandbox allow-scripts, MessagePort" --> T["terminal frame: policy terminal"]
  U -- "iframe sandbox with scripts, popups, modals, downloads" --> R["report frame: policy reports"]
  T -. "connect-src 'none'" .-> S
  R -. "no same origin: no cookies, no storage" .-> U
```

*Figure: each frame has an opaque origin, so neither shares the page's cookies or storage; the terminal frame also has no network.*

## Mechanism

### The three policies

The policies are data in `quality/web/csp.json`. Only the preview server of the browser gates serves them, by path (`scripts/web/browser.mjs`); no server of the product reads the file, and `terminal-frame.html` carries no policy of its own.

#### Policy `main`

Every document except the two frames. The directives, in the order of the file:

| Directive | Value |
|---|---|
| `default-src` | `'none'` |
| `script-src` | `'self'` |
| `style-src` | `'self'` |
| `style-src-attr` | `'none'` |
| `img-src` | `'self'`, `data:` |
| `font-src` | `'self'` |
| `connect-src` | `'self'` |
| `manifest-src` | `'self'` |
| `worker-src` | `'self'` |
| `frame-src` | `'self'` |
| `frame-ancestors` | `'none'` |
| `base-uri` | `'none'` |
| `form-action` | `'self'` |
| `object-src` | `'none'` |
| `require-trusted-types-for` | `'script'` |
| `trusted-types` | `launchway-html` |

The file gives two reasons. `img-src data:` is there because the icon of the page in `index.html` is a `data:` address and the icons of the interface are inline SVG elements, not images. `trusted-types launchway-html` names the one policy, created in `src/kit/SafeHtml.tsx`, the one place HTML is made from text.

#### Policy `terminal`

The document `/terminal-frame.html`, served alone inside an iframe with sandbox `allow-scripts`.

| Directive | Value |
|---|---|
| `default-src` | `'none'` |
| `script-src` | `'self'` |
| `style-src` | `'self'`, `'unsafe-inline'` |
| `connect-src` | `'none'` |
| `img-src` | `'none'` |
| `font-src` | `'none'` |
| `frame-ancestors` | `'self'` |
| `base-uri` | `'none'` |
| `form-action` | `'none'` |
| `object-src` | `'none'` |
| sandbox | `allow-scripts`, also sent as a `sandbox` policy directive |

The only relaxation is `'unsafe-inline'` for styles: the terminal library sets style attributes and creates style elements at run time. The document has no network, no storage and no way to reach the page. `frame-ancestors 'self'` means only the application's own pages may embed the frame, so its messages go to the application. The sandbox is sent as a directive as well as an attribute, so that opening the frame's address as a page of its own does not give its relaxed policy the application's origin.

#### Policy `reports`

The path `/report-files/`, for documents that pipelines produce. Sandbox: `allow-scripts allow-popups allow-modals allow-downloads`.

| Directive | Value |
|---|---|
| `frame-ancestors` | `'self'` |
| `base-uri` | `'none'` |
| `object-src` | `'none'` |

A report is a document a pipeline made, so it runs with a sandbox that gives it no origin: no cookies, no storage, no access to the page that frames it. The sandbox is never `allow-same-origin` together with `allow-scripts`. The sandbox is also sent as a policy directive so that opening the report's address directly gives it the same sandbox.

### HTML from text

Most text is drawn by React, which escapes it. Where HTML must come from text (documentation pages, rendered descriptions), it passes `cleanHtml`:

1. The text is parsed into an inert `<template>` that loads and runs nothing.
2. An element that is not on the allow-list `ELEMENTS`, or is not in the HTML namespace (so `svg` and `math`, whatever is inside them), is removed with its content.
3. An attribute survives only if it is global (`class`, `id`, `title`, `lang`, `dir`, `role`, `data-app`), belongs to its element's list, is `aria-*`, or is `tabindex` with the value `0` or `-1`. Event handlers, `style`, `srcdoc`, `formaction` and `ping` are removed whatever their case.
4. An address (`href`, `src`) must be relative, `http`, `https`, or `mailto` for a link. Protocol-relative addresses, `javascript:` and `data:` are removed.
5. `target` may only be `_blank`, which adds `rel="noopener noreferrer"`. A button's type is forced to `button`.
6. An `id` is kept only when it matches `SAFE_ID` and is prefixed with `c-` (`CONTENT_ID_PREFIX`), so content cannot shadow a global name such as `location`.

`SvgInner` draws an icon from a table in the source, never from text. The Trusted Types policy `launchway-html` returns its input unchanged: the policy is the only way to create a trusted string, and the sanitizer runs before it. The gate allows at most two sites in `SafeHtml.tsx` (`unsafe-html.json`), and fails when a listed file has none.

### The terminal channel

```mermaid
%% alt: The page makes a MessageChannel, posts one end of it to the frame after it loads, the frame says ready, the page sends the configuration, and output and input then travel on the channel only.
sequenceDiagram
  participant P as TerminalFrame.tsx
  participant F as frame.ts (opaque origin)
  P->>P: new MessageChannel
  P->>F: on iframe load: postMessage(hand-over, "*", [end 2])
  F->>F: accept only from window.parent, once, one end
  F->>P: ready (on the channel)
  P->>F: config (read-only, label, font, colors)
  P->>F: output (bytes)
  F->>P: input (data)
  F->>P: resize (cols, rows)
```

*Figure: after the single hand-over every message travels on the channel, so a message from any other source is not a terminal message.*

The frame's origin is opaque and cannot be named, so the hand-over uses the target `"*"`; this is the only use of it. The window is the frame the component created, and the message carries one channel end.

The messages, from `src/terminal/protocol.ts`:

| Direction | Message | Fields and limits |
|---|---|---|
| To the frame | `config` | `readOnly`; `label` up to 300 characters; `fontFamily` matching `^[A-Za-z0-9 ,"'_-]{1,300}$`; `background` and `foreground` colors that match the color pattern |
| To the frame | `output` | `bytes`, a `Uint8Array` of at most 1 MiB (`MAX_OUTPUT_BYTES`) |
| To the frame | `focus` | none |
| From the frame | `ready` | none |
| From the frame | `input` | `data`, 1 to 65536 characters (`MAX_INPUT_CHARS`) |
| From the frame | `resize` | `cols` and `rows`, integers from 1 to 1000 (`MAX_COLUMNS`, `MAX_ROWS`) |

Each parser requires a plain object with exactly its keys and types. The first `config` opens the terminal; output that arrives earlier waits. The application forwards `input` only when the terminal is not watch-only. The frame posts to no window and fetches nothing.

### Build checks

`web-build` reads `dist` and `csp.json`. It fails on each of these:

- A warning, a source map, an absolute local path, or a host that is not allowed.
- An `index.html` that breaks SEC-2.
- A `main` policy that lacks a required directive or has a looser `script-src` or `style-src`.
- More than one relaxed document, or a terminal policy different from SEC-7.
- A report sandbox that has `allow-same-origin`.
- A terminal library reachable from `index.html`.

`web-security` scans the source for the sinks of SEC-4, the iframes of SEC-6, and every `createPolicy("...")` name, which must equal the names in `trusted-types` of `csp.json`. It checks that the constant `FRAME_PATH` equals `terminal.path`, and that licenses are permitted. It also checks that the advisory snapshot matches the lock file and is at most 30 days old, counted from the newest of the commit date, the date of `main` and the start of the run.

## Data model

None. The security state is configuration: `quality/web/csp.json`, `network-allow.json`, `unsafe-html.json` and `install-scripts.json`. The last three are lists of reviewed exceptions, each entry with a reason, and are protected paths.

## Failure modes

| Situation | What happens | Detected by |
|---|---|---|
| Markup in text with a script, handler or `javascript:` address | The element or attribute is removed | `cleanHtml`; `SafeHtml.test.tsx` |
| Code in a source file calls `innerHTML` | The gate fails | `web-security` |
| A built file names a new host | The gate fails until the host is listed with a reason | `web-build` |
| A dependency has an install script | The install fails unless the package is on `install-scripts.json`, and no script runs either way | `web-install` |
| A message to the frame outside the channel | Ignored | `link.ts`; e2e section 4 |
| A malformed message on the channel | Ignored; the terminal goes on | `src/terminal/link.test.ts`, the tests of hostile messages |
| A report asks for the page's storage | It has none: its origin is opaque | `web-e2e` for the policy served with a sample report |
| A page loads something its policy blocks | A policy violation event fails the browser gate | `web-e2e`, `web-accessibility` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Terminal input per message | 65536 characters | `MAX_INPUT_CHARS` |
| Terminal output per message | 1 MiB | `MAX_OUTPUT_BYTES` |
| Terminal size | 1000 columns, 1000 rows | `MAX_COLUMNS`, `MAX_ROWS` |
| Label | 300 characters | `protocol.ts` |
| Sites that make HTML from text | 2 | `unsafe-html.json` |
| Age of the advisory snapshot | 30 days | `scripts/web/security.mjs` |
| Allowed install scripts | `esbuild` and `fsevents`, for the web and docs roots | `install-scripts.json` |

## Trade-offs

**A frame with an opaque origin, not a separate site.**
- *Rejected:* serving the terminal and reports from another host name.
- *Why:* an opaque origin gives no cookies, no storage and no access to the page without a second host, a second certificate and a second deployment.
- *Cost accepted:* a frame cannot use storage, and its address must send its sandbox itself, which is why the policy repeats it as a directive.

**One relaxed policy.**
- *Rejected:* `'unsafe-inline'` for styles in the page.
- *Why:* the terminal library needs it, and only the terminal; confining it to a frame with no network keeps the page's `style-src` at `'self'`.
- *Cost accepted:* a build for the frame of its own, with its own copy of the shared protocol lines.

**A sanitizer before a pass-through Trusted Types policy.**
- *Rejected:* a policy that sanitizes inside `createHTML`.
- *Why:* the allow-list needs the parsed tree, and the template parser gives it before any string is trusted.
- *Cost accepted:* the pass-through policy is safe only because its one caller is `cleanHtml`, which the gate enforces by allowing one file.

**Security rules are not ratchets.**
- *Rejected:* a baseline of allowed unsafe uses that may only shrink.
- *Why:* a baseline tolerates the present count; each rule here is zero.
- *Cost accepted:* a rule that cannot be met without an exception needs a reviewed entry in a protected list.

## Verification

| Check | Holds |
|---|---|
| Gate `web-build` | SEC-1, SEC-2, SEC-3, SEC-7, SEC-8 |
| Gate `web-security` | SEC-4, SEC-6, SEC-13 and the policy names |
| `src/kit/SafeHtml.test.tsx` | SEC-5 |
| `src/terminal/protocol.test.ts`, `src/terminal/link.test.ts`, `src/pages/apps/TerminalFrame.test.tsx` | SEC-9, SEC-10 |
| Gates `web-e2e-1`, `web-e2e-2`, `web-e2e-3`, `web-accessibility-1`, `web-accessibility-2` | SEC-11, SEC-12 |
| `scripts/web/advisories.test.mjs`, `scripts/web/protected.test.mjs` | The advisory rule and the protected paths |

The tests above are required by `quality/web/tests.json`, together with `src/wording.test.ts`, `src/words.test.ts`, `src/terms.test.ts` and `src/kit/kit.test.tsx`.

## Known limits

- **The report policy does not restrict the network.** It sets only `frame-ancestors`, `base-uri` and `object-src`, plus the sandbox. A report document can make requests, as an opaque origin with no cookies and no storage.
- **No server serves `csp.json`.** The preview server of the browser gates sends the policies by path; no server of the product sends them, so no header reaches a deployment. Outside the gates the terminal frame has only its `sandbox` attribute, which does not block network requests.
- **The report policy is checked against a sample document.** The browser gates serve `/report-files/` with its policy and sandbox and assert them; they load no report a pipeline produced.
- **The terminal is embedded by hand in the gate.** The browser gates embed the frame as the application does (shard 1 of `web-e2e`); no route of the application opens a real terminal.
- **Built files are not scanned for blocked constructs.** The check is behavioral: a policy violation in a page that runs fails the gate.
- **The header `X-Launchway-CSRF` has no checker.** The page sends it; the server that would check it does not exist.
