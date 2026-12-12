#!/usr/bin/env node
// Writes reference/expressions.md: a short introduction, then the function reference exactly as the expression
// package generates it (the block between the reference markers of its own page, which a test of the package keeps
// equal to the code). The source is docs/expressions.md of the repository once the package is on the main branch, and
// until then that file on the branch named by DOCS_EXPRESSION_REF (default "expression").
//   node tools/sync-reference.mjs           rewrite the page
//   node tools/sync-reference.mjs --check   fail if the page differs from its source
import { existsSync, readFileSync, writeFileSync } from 'node:fs'
import { execFileSync } from 'node:child_process'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const docs = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const root = resolve(docs, '..')
const target = join(docs, 'reference/expressions.md')
const ref = process.env.DOCS_EXPRESSION_REF || 'expression'
const inTree = join(root, 'docs/expressions.md')
let source
if (existsSync(inTree)) source = readFileSync(inTree, 'utf8')
else {
  try {
    source = execFileSync('git', ['-C', root, 'show', `${ref}:docs/expressions.md`], { encoding: 'utf8', maxBuffer: 1 << 28, stdio: ['ignore', 'pipe', 'ignore'] })
  } catch {
    // Neither the page nor the branch is here (for example a clone that holds only main before the package merged).
    // Rewriting cannot work; checking says so plainly and does not pretend to have compared anything.
    if (process.argv.includes('--check')) { console.log('sync-reference: the source page is not available here; reference/expressions.md was NOT compared'); process.exit(0) }
    console.error('sync-reference: no source page and no branch named ' + ref); process.exit(1)
  }
}
const begin = '<!-- reference:begin -->'
const end = '<!-- reference:end -->'
const a = source.indexOf(begin)
const b = source.indexOf(end)
if (a < 0 || b < a) { console.error('sync-reference: the source has no reference block'); process.exit(1) }
// A template segment written in prose would be read as a page expression: put it in a code span.
const block = source.slice(a + begin.length, b).trim().replace(/(?<!`)\$\{\{ \}\}(?!`)/g, '`${{ }}`')
const page = `# The expression language

<Status s="review" />

This is the reference for the expression language (CEL) as written in the expression package. The package is in review and is not on the main branch yet. Read [the expression language](../learn/the-expression-language.md) first for the ideas.

**This page is generated.** The function table below is copied from the package's own documentation, which a test of the package keeps equal to the code, so it cannot drift. Do not edit it here: change the package, then run \`npm run reference\`.

${block}
`
if (process.argv.includes('--check')) {
  if (!existsSync(target) || readFileSync(target, 'utf8') !== page) { console.error('sync-reference: reference/expressions.md differs from its source; run: npm run reference'); process.exit(1) }
  console.log('sync-reference: reference/expressions.md matches its source')
} else {
  writeFileSync(target, page)
  console.log(`sync-reference: wrote reference/expressions.md (${page.split('\n').length} lines)`)
}
