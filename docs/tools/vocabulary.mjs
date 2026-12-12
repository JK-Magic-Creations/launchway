#!/usr/bin/env node
// The wording check: text on a public page uses the words of record and nothing private.
// It reads vocabulary.json. Code spans and fenced code are not read.
import { readFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { pages } from './pages.mjs'

const docs = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const v = JSON.parse(readFileSync(join(docs, 'vocabulary.json'), 'utf8'))
const checks = [
  ['a retired word', new RegExp(`\\b(${v.retired.join('|')})\\b`)],
  ['British spelling; use the American one', new RegExp(v.britishSpelling, 'i')],
  ...v.shorthand.map((p) => ['shorthand; write the full word', new RegExp(p, 'i')]),
  ...v.private.map((p) => ['text that must not appear on a public page', new RegExp(p)]),
]
let problems = 0
let files = 0
for (const f of pages(docs)) {
  if (v.skip.includes(f)) continue
  files++
  let fenced = false
  readFileSync(join(docs, f), 'utf8').split('\n').forEach((line, i) => {
    if (line.trim().startsWith('```')) { fenced = !fenced; return }
    if (fenced) return
    const text = line.replace(/`[^`]*`/g, '').replace(/\]\([^)]*\)/g, ']')
    for (const [why, re] of checks) {
      const m = re.exec(text)
      if (m) { console.error(`${f}:${i + 1}: "${m[0]}": ${why}`); problems++ }
    }
  })
}
// The glossary must define every term of record.
const glossary = readFileSync(join(docs, 'glossary.md'), 'utf8')
for (const t of Object.keys(v.terms)) {
  if (!new RegExp(`^### ${t}\\b`, 'mi').test(glossary)) { console.error(`glossary.md: no entry for "${t}"`); problems++ }
}
if (problems) { console.error(`check-vocabulary: ${problems} problem(s)`); process.exit(1) }
console.log(`check-vocabulary: ${files} pages use the words of record`)
