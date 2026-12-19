#!/usr/bin/env node
// One source for what is built: docs/status.json. This script writes the tables and counts that come from it and,
// with --check, fails when a page is stale, a count was typed by hand, a link is dead, a status disagrees with the
// page's own front matter, or a page names a branch that is already merged.
//
//   node tools/status.mjs           write the generated parts
//   node tools/status.mjs --check   change nothing; fail on any difference
//
// Generated parts sit between marker lines: <!-- status:NAME --> ... <!-- /status:NAME -->. Edit status.json, not them.
import { existsSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { execFileSync } from 'node:child_process'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const docs = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const check = process.argv.includes('--check')
const problems = []
const bad = (m) => problems.push(m)

// ---- Read and validate status.json --------------------------------------------------------------------------
const src = JSON.parse(readFileSync(join(docs, 'status.json'), 'utf8'))
const STATUSES = { built: 'Built', building: 'Building', planned: 'Planned', decided: 'Decided' }
const TABLE_WORD = { built: 'Built', building: 'Building', planned: 'Planned' } // the one set of words, here and on every page
const FRONT = { built: 'exists', building: 'in-development', planned: 'next' } // the words of a page's `status:`
// A count typed by hand: a number followed by a word that counts, or by a status word.
const TYPED_COUNT = /\b\d+\s+(of\s+\d+|parts?|areas?|rows?|capabilit(?:y|ies)|built|building|planned)\b/i
const STATE_WORD = { building: 'Building', planned: 'Planned', continuing: 'Continuing' }
const DENY = /\b(rewrite|rewrote|rebuild|rebuilt|port|ported|porting)\b|https?:\/\/|\b\d{4}-\d{2}-\d{2}\b/i
const only = (obj, keys, where) => { for (const k of Object.keys(obj)) if (!keys.includes(k)) bad(`status.json: ${where}: unknown field "${k}"`) }
only(src, ['updated', 'scopeTo', 'parts', 'fourWeeks', 'changes'], 'top level')
for (const k of ['updated', 'scopeTo']) if (!/^\d{4}-\d{2}-\d{2}$/.test(src[k] ?? '')) bad(`status.json: ${k} must be a date`)
const parts = src.parts ?? []
const names = new Set()
for (const p of parts) {
  only(p, ['name', 'page', 'status', 'sentence', 'provides'], `part "${p.name}"`)
  for (const k of ['name', 'page', 'sentence']) if (typeof p[k] !== 'string' || p[k].trim() === '') bad(`status.json: a part has no ${k}: ${JSON.stringify(p.name ?? p)}`)
  if (!STATUSES[p.status] || p.status === 'decided') bad(`status.json: part "${p.name}": status must be built, building or planned`)
  if (names.has(p.name)) bad(`status.json: part "${p.name}" appears twice`)
  names.add(p.name)
  for (const k of ['sentence', 'provides']) {
    if (p[k] && DENY.test(p[k])) bad(`status.json: part "${p.name}": ${k} holds text that must not appear (${DENY.exec(p[k])[0]})`)
    if (p[k] && TYPED_COUNT.test(p[k])) bad(`status.json: part "${p.name}": ${k} holds a typed count`)
  }
}
for (const f of src.fourWeeks ?? []) {
  only(f, ['area', 'scope', 'status', 'state', 'builtRows', 'openRows'], `fourWeeks "${f.area}"`)
  if (!STATE_WORD[f.status]) bad(`status.json: fourWeeks "${f.area}": status must be building, planned or continuing`)
  for (const k of ['area', 'scope', 'state']) if (typeof f[k] !== 'string' || f[k].trim() === '') bad(`status.json: a fourWeeks entry has no ${k}`)
  for (const k of ['scope', 'state']) if (DENY.test(f[k] ?? '')) bad(`status.json: fourWeeks "${f.area}": ${k} holds text that must not appear (${DENY.exec(f[k])[0]})`)
}

const changes = src.changes ?? []
for (const c of changes) {
  only(c, ['date', 'text'], 'a change')
  if (!/^\d{4}-\d{2}-\d{2}$/.test(c.date ?? '')) bad(`status.json: a change has no date: ${c.text}`)
  if (DENY.test(c.text ?? '')) bad(`status.json: a change holds text that must not appear (${DENY.exec(c.text)[0]}): ${c.text}`)
  if (TYPED_COUNT.test(c.text ?? '')) bad(`status.json: a change holds a typed count: ${c.text}`)
}
if (changes.some((c, i) => i && c.date > changes[i - 1].date)) bad('status.json: changes must be newest first')
if (changes.length && changes[0].date > src.updated) bad('status.json: a change is dated after "updated"')
// --fresh: fail when "updated" is more than 7 days old. The weekly reset runs this; the ordinary check does not, so a quiet week breaks no merge.
const ageDays = (Date.now() - Date.parse(src.updated)) / 86400000
if (process.argv.includes('--fresh') && !(ageDays <= 7)) bad(`status.json: "updated" is ${src.updated}, more than 7 days old; the Friday reset is due`)

// ---- Links, front matter and merged branches ----------------------------------------------------------------
const front = (file) => {
  const m = /^---\n([\s\S]*?)\n---/.exec(readFileSync(join(docs, file), 'utf8'))
  const o = {}
  for (const l of (m?.[1] ?? '').split('\n')) { const k = /^([a-z]+):\s*(.*)$/.exec(l); if (k) o[k[1]] = k[2].replace(/^"|"$/g, '') }
  return o
}
const mdFiles = (dir) => readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
  e.name === 'node_modules' || e.name === '.vitepress' ? [] : e.isDirectory() ? mdFiles(join(dir, e.name)) : e.name.endsWith('.md') ? [join(dir, e.name)] : [])
const checkLinks = (text, from, where) => {
  for (const m of text.matchAll(/\]\(([^)\s]+)\)/g)) {
    const t = m[1].split('#')[0]
    if (!t || /^[a-z]+:/.test(t)) continue
    if (!existsSync(resolve(docs, dirname(from), t))) bad(`${where}: link to a page that does not exist: ${m[1]}`)
  }
}
for (const p of parts) {
  if (!existsSync(join(docs, p.page))) { bad(`status.json: part "${p.name}": page ${p.page} does not exist`); continue }
  const fm = front(p.page)
  if (fm.status !== FRONT[p.status]) bad(`${p.page}: front matter status "${fm.status}" disagrees with status.json (${p.status}); the page must say "${FRONT[p.status]}"`)
}
for (const f of src.fourWeeks ?? []) checkLinks(f.state, 'roadmap.md', `status.json: fourWeeks "${f.area}"`)
// The README sits above docs/. A copy of docs/ alone (the pre-merge site check) has none, and then its blocks and links are not checked.
const hasReadme = existsSync(join(docs, '../README.md'))
if (hasReadme) {
  const readme = readFileSync(join(docs, '../README.md'), 'utf8')
  for (const m of readme.matchAll(/\]\(([^)\s]+)\)|src="([^"]+)"/g)) {
    const t = (m[1] ?? m[2]).split('#')[0]
    if (t && !/^[a-z]+:/.test(t) && !existsSync(resolve(docs, '..', t))) bad(`README.md: link to a file that does not exist: ${t}`)
  }
  if (/https?:\/\//.test(readme.replace(/\]\([^)]*\)/g, ''))) bad('README.md: an outside address outside a link; the README loads nothing from another site')
}
const git = (...a) => { try { return execFileSync('git', a, { cwd: docs, stdio: ['ignore', 'pipe', 'ignore'] }).toString().trim() } catch { return null } }
const mainRef = ['main', 'origin/main'].find((r) => git('rev-parse', '--verify', '-q', r) !== null)
if (!mainRef) console.error('check-status: note: no main or origin/main ref in this checkout, so merged branches named in front matter were not checked (CI fetches full history)')
else {
  for (const f of mdFiles(docs)) {
    const b = front(relative(docs, f)).branch
    const ref = b && [b, `origin/${b}`].find((r) => git('rev-parse', '--verify', '-q', r) !== null)
    if (ref && git('rev-list', '--count', `${mainRef}..${ref}`) === '0') bad(`${relative(docs, f)}: front matter names branch ${b}, which is already merged into main; remove the line`)
  }
}

// ---- Generated parts ----------------------------------------------------------------------------------------
const link = (page, from) => (from === '../README.md' ? `docs/${page}` : relative(dirname(from), page) || page)
const row = (cells) => `| ${cells.join(' | ')} |`
const of = (s) => parts.filter((p) => p.status === s)
const areaTable = (ps, from) => ['| Area | Status | In one sentence |', '|---|---|---|', ...ps.map((p) => row([`[${p.name}](${link(p.page, from)})`, TABLE_WORD[p.status], p.sentence]))].join('\n')
const countsSentence = () => `Of ${parts.length} parts of the platform, ${of('built').length} are built, ${of('building').length} are being built and ${of('planned').length} are planned. Updated ${src.updated}.`

// The feature ledger: count the Status column of every row of every area page.
const featDir = join(docs, 'reference/features')
const featOrder = readdirSync(featDir).filter((f) => f.endsWith('.md'))
const areaCounts = []
const ledgerRows = []
for (const f of featOrder) {
  const lines = readFileSync(join(featDir, f), 'utf8').split('\n')
  const c = { built: 0, building: 0, planned: 0 }
  for (const l of lines) {
    if (!l.startsWith('|') || /^\|\s*(Capability|---)/.test(l)) continue
    const st = /\|\s*(Built|Building|Planned)\s*\|\s*$/.exec(l)?.[1]
    if (st) { c[st.toLowerCase()]++; ledgerRows.push({ cap: l.split('|')[1].trim(), status: st, file: f }) }
    else if (/^\|.*\|\s*$/.test(l) && l.split('|').length > 4) bad(`reference/features/${f}: a row has no status in its last column: ${l.slice(0, 70)}`)
  }
  const title = /^title:\s*"?Feature ledger: ([^"\n]+)"?/m.exec(lines.join('\n'))?.[1]
  areaCounts.push({ f, title, ...c, rows: c.built + c.building + c.planned })
}
const sum = (k) => areaCounts.reduce((a, c) => a + c[k], 0)
const ledgerTable = () => ['| Area | Rows | Built | Building | Planned |', '|---|---|---|---|---|',
  ...areaCounts.map((c) => row([`[${c.title}](features/${c.f})`, c.rows, c.built, c.building, c.planned])),
  row(['**All areas**', `**${sum('rows')}**`, `**${sum('built')}**`, `**${sum('building')}**`, `**${sum('planned')}**`])].join('\n')

// The roadmap and the ledger cannot disagree about a capability both name: a four-week entry lists, by the start of the ledger
// row's text, the rows it says are built (builtRows) and the rows it says are not (openRows).
for (const f of src.fourWeeks ?? []) {
  for (const [key, want] of [['builtRows', true], ['openRows', false]]) {
    for (const pre of f[key] ?? []) {
      const hit = ledgerRows.filter((r) => r.cap.startsWith(pre))
      if (hit.length !== 1) { bad(`status.json: fourWeeks "${f.area}": ${key} "${pre}" matches ${hit.length} ledger rows, not one`); continue }
      if ((hit[0].status === 'Built') !== want) bad(`status.json: fourWeeks "${f.area}" says "${pre}" is ${want ? 'built' : 'not built'}, and the ledger row in ${hit[0].file} is ${hit[0].status}`)
    }
  }
}
// Every table of a ledger page has the same number of cells in every row as its header row.
for (const f of featOrder) {
  let width = 0
  readFileSync(join(featDir, f), 'utf8').split('\n').forEach((l, i) => {
    if (!l.startsWith('|')) { width = 0; return }
    const cells = l.replace(/\\\|/g, '').split('|').length - 2
    if (!width) width = cells
    else if (cells !== width) bad(`reference/features/${f}:${i + 1}: a table row has ${cells} cells, its header has ${width}`)
  })
}
// No page types a count of parts by status, in the generated pages or anywhere else.
for (const f of mdFiles(docs)) {
  const text = readFileSync(f, 'utf8').replace(/<!-- status:(\w+) -->[\s\S]*?<!-- \/status:\1 -->/g, '').replace(/```[\s\S]*?```/g, '')
  const m = /\b\d+\s+(built|building|planned)\b|\b\d+ of \d+ (parts|areas)\b/i.exec(text)
  if (m) bad(`${relative(docs, f)}: a count typed by hand ("${m[0]}")`)
}

const blocks = {
  'concepts/index.md': {
    areas: () => ['### Built', '', areaTable(of('built'), 'concepts/index.md'), '', '### Building', '', areaTable(of('building'), 'concepts/index.md'), '', '### Planned', '', areaTable(of('planned'), 'concepts/index.md')].join('\n'),
    counts: countsSentence,
  },
  'roadmap.md': {
    counts: countsSentence,
    now: () => ['| Area | Status | What it provides |', '|---|---|---|', ...parts.filter((p) => p.status !== 'planned').map((p) => row([`[${p.name}](${p.page})`, TABLE_WORD[p.status], p.provides ?? p.sentence]))].join('\n'),
    fourweeks: () => ['| Area | Scope | State |', '|---|---|---|', ...src.fourWeeks.map((f) => row([f.area, f.scope, `${STATE_WORD[f.status]}. ${f.state}`]))].join('\n'),
    changes: () => ['| Date | What changed |', '|---|---|', ...changes.map((c) => row([c.date, c.text]))].join('\n'),
    window: () => `The scope below covers the next four weeks, to ${src.scopeTo}.`,
  },
  'reference/feature-ledger.md': { areas: ledgerTable },
  '../README.md': {
    counts: countsSentence,
    areas: () => areaTable(parts, '../README.md'),
  },
}
const patch = (file, text, name, body) => {
  const re = new RegExp(`(<!-- status:${name} -->)[\\s\\S]*?(<!-- /status:${name} -->)`)
  if (!re.test(text)) { bad(`${file}: no marker pair for status:${name}`); return text }
  return text.replace(re, (_, a, b) => `${a}\n${body}\n${b}`)
}
const changed = []
const write = (file, next, prev) => { if (next !== prev) { changed.push(file); if (!check) writeFileSync(join(docs, file), next) } }
for (const [file, bl] of Object.entries(blocks)) {
  if (file === '../README.md' && !hasReadme) continue
  const prev = readFileSync(join(docs, file), 'utf8')
  let next = prev
  for (const [name, fn] of Object.entries(bl)) next = patch(file, next, name, fn())
  // Outside the markers no count may be typed by hand.
  const outside = next.replace(/<!-- status:(\w+) -->[\s\S]*?<!-- \/status:\1 -->/g, '').replace(/^---[\s\S]*?\n---/, '').replace(/\d{4}-\d{2}-\d{2}/g, '')
  const typed = TYPED_COUNT.exec(outside)
  if (typed) bad(`${file}: a count typed by hand ("${typed[0]}"); counts come from status.json and the ledger rows`)
  write(file, next, prev)
}
// Each area page of the ledger opens with its row count.
for (const c of areaCounts) {
  const file = `reference/features/${c.f}`
  const prev = readFileSync(join(docs, file), 'utf8')
  const next = prev.replace(/(\*\*In short\.\*\* )(\d+) (capabilit(?:y|ies))( in this area)/, (_, a, _n, _w, d) => `${a}${c.rows} ${c.rows === 1 ? 'capability' : 'capabilities'}${d}`)
  write(file, next, prev)
}
if (changed.length && check) for (const f of changed) bad(`${f}: stale; run: node tools/status.mjs`)
if (problems.length) { for (const p of problems) console.error(p); console.error(`check-status: ${problems.length} problem(s)`); process.exit(1) }
console.log(check ? `check-status: ${parts.length} parts, ${sum('rows')} ledger rows; every generated part is current` : `status: wrote ${changed.length} file(s): ${changed.join(', ') || 'none'}`)
