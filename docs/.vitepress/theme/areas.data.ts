// The parts of the platform and their status, read from docs/status.json: the one source for what is built. The
// landing page and every generated table (tools/status.mjs) read the same file, so they cannot disagree.
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

export type State = 'built' | 'building' | 'planned'
export interface Area { name: string; link: string; status: State; sentence: string }
declare const data: Area[]
export { data }

const file = join(dirname(fileURLToPath(import.meta.url)), '../../status.json')

export default {
  watch: [file],
  load(): Area[] {
    const src = JSON.parse(readFileSync(file, 'utf8'))
    if (!Array.isArray(src.parts) || src.parts.length === 0) throw new Error('status.json: no parts')
    // link is the page without its .md, from the site root.
    return src.parts.map((p: { name: string; page: string; status: State; sentence: string }) => ({ name: p.name, link: p.page.replace(/\.md$/, ''), status: p.status, sentence: p.sentence }))
  },
}
