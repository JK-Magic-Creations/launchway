<script setup lang="ts">
import { withBase } from 'vitepress'
import { data as areas } from '../areas.data'

const page = (path: string) => (path.endsWith('/') ? withBase(path) : withBase(path + '.html'))

// The platform diagram is the one drawn on index.md (inside the repository-host fallback) and on the Overview page; the
// key is the hash of its source (tools/pages.mjs diagramKey). Change the source there and update the key here.
const platformDiagram = 'c1202bce7f889e6e'
const diagram = (theme: string) => withBase(`/diagrams/${platformDiagram}.${theme}.svg`)

// The words shown for the status of an area (the gate's table words are Exists, In development and Next).
const label: Record<string, string> = { Exists: 'Built', 'In development': 'Building', Next: 'Planned' }
const chip: Record<string, string> = { Exists: 'merged', 'In development': 'building', Next: 'planned' }
const columns = [
  { status: 'Exists', title: 'What works today', note: 'On the main branch and covered by the checks.' },
  { status: 'In development', title: 'What is being built', note: 'On a branch or partly merged. Details can change.' },
  { status: 'Next', title: 'What is planned', note: 'Specified, not built. The design pages state what is fixed.' },
]
const inColumn = (s: string) => areas.filter((a) => a.status === s)

const differences = [
  { title: 'Every Organization is walled off', status: 'Exists', link: '/concepts/tenancy',
    text: 'A row-level policy in the database keeps each Organization\'s rows from every other. No query can leave it out, and a test proves it for every table.' },
  { title: 'Every action is on the record', status: 'In development', link: '/concepts/ledger',
    text: 'A change writes its ledger entry in the same transaction as the change. The record exists exactly when the change does, with no logging to remember.' },
  { title: 'Pipelines and libraries live in Git', status: 'Next', link: '/concepts/next/library',
    text: 'A pipeline is a file at a commit. A shared library is used at an exact tag, stored once and never moved, so a re-run runs exactly what the first run ran.' },
  { title: 'Secrets stay with you', status: 'Next', link: '/concepts/next/stations',
    text: 'The platform holds references, not values. Your Station resolves each secret on your side, and the value never reaches the platform.' },
  { title: 'Nothing fetched from third parties at run time', status: 'Next', link: '/architecture/library/extensions',
    text: 'Library versions and extensions are pulled in, scanned, approved and stored before they run. The platform has no path that downloads code while it works.' },
  { title: 'Checks a change cannot edit', status: 'Next', link: '/concepts/protected-pipeline-definitions',
    text: 'Built for code written by people and by AI agents: a change that touches a protected pipeline or policy file is judged by the target branch\'s definitions and needs a Clearance.' },
  { title: 'Every feature free, self-hosted or hosted', status: 'Decided', link: '/open-decisions',
    text: 'There are no tiers and no feature behind a license key. The hosted service charges for usage only: storage and Flight minutes, at visible limits.' },
]
const chipOf = (s: string) => chip[s] ?? 'review'
const labelOf = (s: string) => label[s] ?? s

const doors = [
  { title: 'Understand it', text: 'What Launchway is, how it is different, and where it stands.', link: '/overview/' },
  { title: 'Use it', text: 'Task-first guides: run the server, pipelines, the shared library and Git hosting.', link: '/guide/' },
  { title: 'Read the design', text: 'Invariants, mechanisms, failure modes and trade-offs, part by part.', link: '/design/' },
  { title: 'Contribute', text: 'Build and check this repository, and the rules a change must pass.', link: '/development/' },
]
</script>

<template>
  <div class="lw-landing">
    <section class="lw-hero" aria-labelledby="lw-hero-title">
      <h1 id="lw-hero-title">Launchway</h1>
      <p class="lw-tagline">Git hosting, pipelines and delivery in one platform, with every Organization walled off and every action on the record.</p>
      <p class="lw-lead">
        One developer starts with no setup. An enterprise adds rules, Clearances and audits. Both write the same pipeline: an enterprise adds layers on top, never a different format.
        Run it yourself or use the hosted service; the product is the same.
      </p>
      <div class="lw-actions">
        <a v-for="(d, i) in doors" :key="d.title" class="lw-button" :class="{ primary: i === 0 }" :href="page(d.link)">{{ d.title }}</a>
      </div>
    </section>

    <section class="lw-section" aria-labelledby="lw-diff">
      <h2 id="lw-diff">What makes it different</h2>
      <div class="lw-tiles">
        <a v-for="d in differences" :key="d.title" class="lw-tile" :href="page(d.link)">
          <span class="chip" :class="chipOf(d.status)">{{ labelOf(d.status) }}</span>
          <h3>{{ d.title }}</h3>
          <p>{{ d.text }}</p>
        </a>
      </div>
    </section>

    <section class="lw-section" aria-labelledby="lw-shape">
      <h2 id="lw-shape">How it fits together</h2>
      <p class="lw-note">The server plans, stores and records. Only your Station touches your systems, and it opens every connection itself.</p>
      <figure class="diagram">
        <img class="dia-light" :src="diagram('light')" alt="People, AI agents and Git events reach the Launchway server, which holds Git hosting, pipelines, the shared library and records; a Station on the customer's side connects out to it, claims steps and reaches the customer's secrets, registries and environments." loading="lazy">
        <img class="dia-dark" :src="diagram('dark')" alt="People, AI agents and Git events reach the Launchway server, which holds Git hosting, pipelines, the shared library and records; a Station on the customer's side connects out to it, claims steps and reaches the customer's secrets, registries and environments." loading="lazy">
      </figure>
    </section>

    <section class="lw-section" aria-labelledby="lw-status">
      <h2 id="lw-status">Where it stands</h2>
      <p class="lw-note">Launchway is being rebuilt in the open, foundation first. A page never describes a planned part as working: each page carries its status at the top.</p>
      <div class="lw-status">
        <div v-for="c in columns" :key="c.status" class="lw-col">
          <h3><span class="chip" :class="chip[c.status]">{{ label[c.status] }}</span> {{ c.title }}</h3>
          <p class="lw-col-note">{{ c.note }}</p>
          <ul>
            <li v-for="a in inColumn(c.status)" :key="a.name"><a :href="page('/concepts/' + a.link)">{{ a.name }}</a></li>
          </ul>
        </div>
      </div>
      <p class="lw-more"><a :href="page('/roadmap')">Read the roadmap</a>: this week's work and the order of what comes next.</p>
    </section>

    <section class="lw-section" aria-labelledby="lw-start">
      <h2 id="lw-start">Start here</h2>
      <div class="lw-tiles four">
        <a v-for="d in doors" :key="d.title" class="lw-tile" :href="page(d.link)">
          <h3>{{ d.title }}</h3>
          <p>{{ d.text }}</p>
        </a>
      </div>
    </section>
  </div>
</template>

<style scoped>
.lw-landing { max-width: 1152px; margin: 0 auto; padding: 48px 24px 64px; }
.lw-hero h1 { font-size: 48px; line-height: 1.1; font-weight: 700; letter-spacing: -0.02em; margin: 0 0 16px; color: var(--vp-c-text-1); }
.lw-tagline { font-size: 26px; line-height: 1.35; font-weight: 600; color: var(--vp-c-text-1); margin: 0 0 16px; max-width: 34em; }
.lw-lead { font-size: 17px; line-height: 1.6; color: var(--vp-c-text-2); margin: 0 0 24px; max-width: 46em; }
.lw-actions { display: flex; flex-wrap: wrap; gap: 12px; }
.lw-button { display: inline-block; padding: 8px 20px; border-radius: 20px; border: 1px solid var(--vp-c-divider); font-weight: 600; font-size: 15px; color: var(--vp-c-text-1); background: var(--vp-c-bg-soft); text-decoration: none; transition: border-color .2s; }
.lw-button:hover { border-color: var(--vp-c-brand-1); }
.lw-button.primary { background: var(--vp-c-brand-3); border-color: var(--vp-c-brand-3); color: #fff; }
.lw-button:focus-visible, .lw-tile:focus-visible { outline: 2px solid var(--vp-c-brand-1); outline-offset: 3px; }
.lw-section { padding: 32px 0 0; border-top: 1px solid var(--vp-c-divider); margin-top: 32px; }
.lw-section h2 { font-size: 24px; font-weight: 700; margin: 0 0 12px; color: var(--vp-c-text-1); border: 0; padding: 0; }
.lw-note { color: var(--vp-c-text-2); margin: 0 0 16px; max-width: 46em; }
.lw-tiles { display: grid; grid-template-columns: repeat(3, 1fr); gap: 16px; margin-bottom: 12px; }
.lw-tiles.four { grid-template-columns: repeat(4, 1fr); }
.lw-tile { display: block; padding: 16px 18px; border: 1px solid var(--vp-c-divider); border-radius: 12px; background: var(--vp-c-bg-soft); color: inherit; text-decoration: none; transition: border-color .2s; }
.lw-tile:hover { border-color: var(--vp-c-brand-1); }
.lw-tile h3 { margin: 8px 0 6px; font-size: 17px; font-weight: 600; color: var(--vp-c-text-1); }
.lw-tile p { margin: 0; font-size: 14px; line-height: 1.55; color: var(--vp-c-text-2); }
@media (min-width: 961px) { .lw-tiles:not(.four) > .lw-tile:last-child:nth-child(3n+1) { grid-column: 1 / -1; } }
.lw-more { margin-top: 16px; }
.lw-status { display: grid; grid-template-columns: repeat(3, 1fr); gap: 16px; }
.lw-col { padding: 16px 18px; border: 1px solid var(--vp-c-divider); border-radius: 12px; }
.lw-col h3 { margin: 0 0 4px; font-size: 17px; font-weight: 600; color: var(--vp-c-text-1); display: flex; gap: 8px; align-items: baseline; }
.lw-col-note { margin: 0 0 8px; font-size: 13px; color: var(--vp-c-text-2); }
.lw-col ul { margin: 0; padding-left: 18px; line-height: 1.8; font-size: 15px; }
.lw-col a { color: var(--vp-c-brand-1); }
@media (max-width: 960px) { .lw-tiles, .lw-tiles.four, .lw-status { grid-template-columns: repeat(2, 1fr); } }
@media (max-width: 600px) { .lw-landing { padding: 24px 16px 48px; } .lw-hero h1 { font-size: 34px; } .lw-tagline { font-size: 21px; } .lw-tiles, .lw-tiles.four, .lw-status { grid-template-columns: 1fr; } }
</style>
