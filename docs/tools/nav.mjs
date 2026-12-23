#!/usr/bin/env node
// The in-product help is built from this folder (docs/learn/nav.json lists its pages). Every slug listed must be a page
// and every page that belongs in Learn must be listed. Slugs: docs/x.md and docs/learn/x.md are "x"; docs/a/b.md is "a/b".
import { readFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { pages } from './pages.mjs'

const docs = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const EXCLUDED = [/^roadmap(\/|\.md$)/, /^contributing\//, /^development\//, /^tools\//, /^index\.md$/, /^features\.md$/, /^gates\.md$/]
const slug = (f) => f.replace(/^learn\//, '').replace(/\.md$/, '')
const inLearn = new Map(pages(docs).filter((f) => !EXCLUDED.some((r) => r.test(f))).map((f) => [slug(f), f]))
const nav = JSON.parse(readFileSync(join(docs, 'learn/nav.json'), 'utf8'))
const listed = new Set()
let problems = 0
const bad = (m) => { console.error('nav.json: ' + m); problems++ }
const slugOf = (i) => (typeof i === 'string' ? i : i.slug)
for (const s of nav.sections) for (const i of s.items) {
  const x = slugOf(i)
  if (!inLearn.has(x)) bad(`section "${s.id}" lists "${x}", which is not a page`)
  listed.add(x)
}
for (const p of nav.paths) for (const x of p.steps) if (!inLearn.has(x)) bad(`path "${p.id}" lists "${x}", which is not a page`)
for (const x of inLearn.keys()) if (!listed.has(x)) bad(`the page "${x}" is in Learn but not listed in any section`)
if (problems) { console.error(`check-nav: ${problems} problem(s)`); process.exit(1) }
console.log(`check-nav: ${listed.size} pages listed in ${nav.sections.length} sections and ${nav.paths.length} paths`)
