// The areas and their status, read from the table "Areas" of concepts/index.md, so the landing page and that page
// show one table.
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

export interface Area { name: string; link: string; status: string; sentence: string }
declare const data: Area[]
export { data }

const file = join(dirname(fileURLToPath(import.meta.url)), '../../concepts/index.md')

export default {
  watch: [file],
  load(): Area[] {
    const out: Area[] = []
    let inAreas = false
    for (const line of readFileSync(file, 'utf8').split('\n')) {
      if (line.startsWith('## ')) inAreas = line.trim() === '## Areas'
      if (!inAreas || !line.startsWith('|')) continue
      const cells = line.trim().replace(/^\||\|$/g, '').split('|').map((c) => c.trim())
      const m = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(cells[0] ?? '')
      if (m && cells.length >= 3) out.push({ name: m[1], link: m[2].replace(/\.md$/, ''), status: cells[1], sentence: cells[2] })
    }
    if (out.length === 0) throw new Error('concepts/index.md: the table "Areas" has no row')
    return out
  },
}
