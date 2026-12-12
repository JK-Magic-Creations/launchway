// Shared by the tools: the Markdown pages of the site and the diagrams in them.
import { createHash } from 'node:crypto'
import { readdirSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'

const SKIP = [/^node_modules\//, /^\.vitepress\//, /^public\//, /^README\.md$/]

function walk(dir) {
  return readdirSync(dir).flatMap((n) => {
    const p = join(dir, n)
    return statSync(p).isDirectory() ? walk(p) : [p]
  })
}

/** The Markdown pages of the site, as paths below docs/. */
export function pages(docs) {
  return walk(docs)
    .map((f) => relative(docs, f).split('\\').join('/'))
    .filter((f) => f.endsWith('.md') && !SKIP.some((r) => r.test(f)))
    .sort()
}

/** The name a diagram's drawing is kept under: a hash of its source. */
export const diagramKey = (src) => createHash('sha256').update(src.trim()).digest('hex').slice(0, 16)

/** Every mermaid block of a Markdown text. */
export function diagramBlocks(src) {
  return [...src.matchAll(/```mermaid\n([\s\S]*?)```/g)].map((m) => m[1])
}
