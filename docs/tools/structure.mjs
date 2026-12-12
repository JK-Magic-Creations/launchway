#!/usr/bin/env node
// The structure check: every page states its front matter and appears in the sidebar.
//   title, level, status (exists | in-development | next) and question are required; the status is shown above the page
//   by the theme, so no page types it. Every page except the landing page must be linked from docs/.vitepress/config.mts.
//   Every address in docs/redirects.json `published` has a page or a redirect to a page.
import { readFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { pages } from './pages.mjs'

const docs = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const LEVELS = ['frame', 'concepts', 'architecture', 'internals', 'reference', 'how-to', 'contributing']
const STATUSES = ['exists', 'in-development', 'next']
const config = readFileSync(join(docs, '.vitepress/config.mts'), 'utf8')
const linked = new Set([...config.matchAll(/link: '([^']+)'/g)].map((m) => m[1]))
const want = (f) => '/' + (f.endsWith('/index.md') ? f.slice(0, -8) : f.replace(/\.md$/, ''))
let problems = 0
const bad = (f, m) => { console.error(`${f}: ${m}`); problems++ }
let n = 0
for (const f of pages(docs)) {
  n++
  const text = readFileSync(join(docs, f), 'utf8')
  const fm = /^---\n([\s\S]*?)\n---\n/.exec(text)
  if (!fm) { bad(f, 'no front matter'); continue }
  const get = (k) => new RegExp(`^${k}:\\s*(.+)$`, 'm').exec(fm[1])?.[1].trim().replace(/^"(.*)"$/, '$1')
  if (!get('title')) bad(f, 'front matter has no title')
  if (!LEVELS.includes(get('level'))) bad(f, `front matter level must be one of ${LEVELS.join(', ')}`)
  if (!STATUSES.includes(get('status'))) bad(f, `front matter status must be one of ${STATUSES.join(', ')}`)
  if (!get('question')) bad(f, 'front matter has no question')
  if (get('status') === 'in-development' && !get('branch')) bad(f, 'an in-development page names its branch in front matter (branch: name)')
  if (/<Status\b/.test(text)) bad(f, 'a page does not type its status: the theme shows it from the front matter')
  if (f !== 'index.md' && !linked.has(want(f))) bad(f, `not in the sidebar of docs/.vitepress/config.mts (${want(f)})`)
}
// Every address the site has published still answers: with its page, or with a redirect to a page that exists.
const { published, redirects } = JSON.parse(readFileSync(join(docs, 'redirects.json'), 'utf8'))
const have = new Set(pages(docs))
for (const old of published) {
  const to = redirects[old]
  if (have.has(old) && to) bad(old, 'has a page and a redirect: remove one')
  else if (!have.has(old) && !to) bad(old, 'was published, has no page and no redirect in docs/redirects.json')
}
for (const [from, to] of Object.entries(redirects)) {
  if (!published.includes(from)) bad(from, 'is a redirect but not in the published list of docs/redirects.json')
  if (!have.has(to)) bad(from, `redirects to ${to}, which is not a page`)
}
// An invariant id is defined once on the whole site: the first cell of a table row such as `| TEN-3 |`. A bare letter and
// number would collide between parts, so an id starts with the letters of its part.
const ids = new Map()
for (const f of pages(docs)) {
  let fenced = false
  for (const line of readFileSync(join(docs, f), 'utf8').split('\n')) {
    if (line.startsWith('```')) { fenced = !fenced; continue }
    const m = !fenced && /^\|\s*([A-Z]+(?:-[A-Z]+)?-?\d+)\s*\|/.exec(line)
    if (!m) continue
    if (ids.has(m[1])) bad(f, `the invariant id ${m[1]} is also defined in ${ids.get(m[1])}`)
    else ids.set(m[1], f)
  }
}
// The status tables of the frame (the areas of concepts/index.md, "Now" of roadmap.md) say what the front matter of the page they link to says.
const WORDS = { exists: 'Exists', 'in-development': 'In development', next: 'Next' }
for (const [file, heading] of [['concepts/index.md', '## Areas'], ['roadmap.md', '## Now']]) {
  let inside = false
  for (const line of readFileSync(join(docs, file), 'utf8').split('\n')) {
    if (line.startsWith('## ')) inside = line.trim() === heading
    if (!inside || !line.startsWith('|')) continue
    const cells = line.trim().replace(/^\||\|$/g, '').split('|').map((c) => c.trim())
    const m = /^\[[^\]]+\]\(([^)#]+\.md)\)$/.exec(cells[0] ?? '')
    if (!m) continue
    const target = join(dirname(file), m[1]).split('\\').join('/')
    const fm = /^status:\s*(\S+)/m.exec(readFileSync(join(docs, target), 'utf8'))
    if (WORDS[fm?.[1]] !== cells[1]) bad(file, `${m[1]} is "${cells[1]}" in the table and "${fm?.[1]}" in its front matter`)
  }
}
if (problems) { console.error(`check-structure: ${problems} problem(s)`); process.exit(1) }
console.log(`check-structure: ${n} pages have front matter and a place in the sidebar; ${published.length} published addresses answer (${Object.keys(redirects).length} by redirect)`)
