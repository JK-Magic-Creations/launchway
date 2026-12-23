// The portal's features. Their words are docs/portal/features.json; their states are never written there: each one is
// read from the part of docs/status.json or the ledger rows that the feature names, and a name that no longer matches
// stops the build.
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

export type State = 'works' | 'building' | 'planned'
export interface Feature {
  id: string
  name: string
  line: string
  detail: string
  example?: string
  limit?: string
  state: State
  source: string
}
export interface Group {
  name: string
  features: Feature[]
}
type From = { part: string } | { rows: { area: string; row: string }[] }

const docs = join(dirname(fileURLToPath(import.meta.url)), '../../..')
const read = (path: string) => readFileSync(join(docs, path), 'utf8')

const ledger = new Map<string, string[][]>()
function rows(area: string): string[][] {
  let found = ledger.get(area)
  if (!found) {
    found = read(`reference/features/${area}.md`)
      .split('\n')
      .filter((line) => line.startsWith('| '))
      .map((line) => line.split(' | '))
    ledger.set(area, found)
  }
  return found
}

function stateOf(id: string, from: From, parts: { name: string; status: string }[]): [State, string] {
  if ('part' in from) {
    const part = parts.find((p) => p.name === from.part)
    if (!part) throw new Error(`portal/features.json: ${id}: docs/status.json has no part "${from.part}"`)
    return [part.status === 'built' ? 'works' : (part.status as State), `docs/status.json, ${part.name}`]
  }
  const states = from.rows.map(({ area, row }) => {
    const hit = rows(area).filter((cells) => cells[0].slice(2).startsWith(row))
    if (hit.length !== 1) throw new Error(`portal/features.json: ${id}: ${hit.length} rows of ${area}.md start "${row}"`)
    return hit[0][hit[0].length - 1].replace('|', '').trim()
  })
  const state = states.every((s) => s === 'Built') ? 'works' : states.every((s) => s === 'Planned') ? 'planned' : 'building'
  const areas = [...new Set(from.rows.map((r) => r.area))]
  return [state, areas.map((a) => `docs/reference/features/${a}.md`).join(', ')]
}

declare const data: Group[]
export { data }

export default {
  watch: ['../../../portal/features.json', '../../../status.json', '../../../reference/features/*.md'],
  load(): Group[] {
    const parts = JSON.parse(read('status.json')).parts
    const file = JSON.parse(read('portal/features.json')) as {
      groups: { name: string; features: (Omit<Feature, 'state' | 'source'> & { from: From })[] }[]
    }
    return file.groups.map((group) => ({
      name: group.name,
      features: group.features.map(({ from, ...feature }) => {
        const [state, source] = stateOf(feature.id, from, parts)
        return { ...feature, state, source }
      }),
    }))
  },
}
