<script setup lang="ts">
import { computed, ref } from 'vue'
import { withBase } from 'vitepress'
import { data as areas } from '../areas.data'
import { icons } from './icons'

const page = (path: string) => (path.endsWith('/') ? withBase(path) : withBase(path + '.html'))

// ---- Status: where the numbers and words come from ---------------------------------------------------------------
// STATUS-HOOK (slice S2): every status and count on this page is read from `areas`, which is the "Areas" table of
// concepts/index.md. When S2 adds the generated status file, replace the body of `statusOf` and `areaOf` to read it;
// nothing else on this page types a status or a number.
const areaOf = (name: string) => areas.find((a) => a.name === name)
const statusOf = (name: string, fallback = 'Next') => areaOf(name)?.status ?? fallback

// The words shown for a status (the table's words are Exists, In development and Next).
const label: Record<string, string> = { Exists: 'Built', 'In development': 'Building', Next: 'Planned', Decided: 'Decided' }
const chip: Record<string, string> = { Exists: 'merged', 'In development': 'building', Next: 'planned', Decided: 'review' }
const labelOf = (s: string) => label[s] ?? s
const chipOf = (s: string) => chip[s] ?? 'review'

const columns = [
  { status: 'Exists', title: 'Built', note: 'On the main branch and covered by the checks.' },
  { status: 'In development', title: 'Building', note: 'On a branch or partly merged. Details can change.' },
  { status: 'Next', title: 'Planned', note: 'Specified, not built. The design pages state what is fixed.' },
]
const inColumn = (s: string) => areas.filter((a) => a.status === s)
const counts = computed(() => columns.map((c) => ({ ...c, n: inColumn(c.status).length })))
const total = computed(() => areas.length)

// ---- The path of a change, drawn in the hero ---------------------------------------------------------------------
// Each stage is an area of the platform; its status and caption are read from that area, so the figure is exactly as
// built as the areas are.
const stages = [
  { label: 'Push', area: 'Git hosting', fallback: 'A change reaches a repository: a push, a pull request or a trigger.' },
  { label: 'Plan', area: 'Pipelines', fallback: 'The pipeline file at that commit becomes a Flight of steps.' },
  { label: 'Run', area: 'Stations', fallback: 'A Station on your side claims each step and runs it.' },
  { label: 'Store', area: 'Blob storage', fallback: 'Logs and artifacts are kept, sealed, under the Organization\'s own prefix.' },
  { label: 'Record', area: 'Entry ledger', fallback: 'Every change writes its entry in the same transaction.' },
  { label: 'Deliver', area: 'Machines and images', fallback: 'Images and machines are rolled out by digest.' },
].map((s) => {
  const a = areaOf(s.area)
  return { label: s.label, area: s.area, status: a?.status ?? 'Next', link: a ? '/concepts/' + a.link : '/concepts/', note: a?.sentence ?? s.fallback }
})
const active = ref(-1)

// ---- Tiles --------------------------------------------------------------------------------------------------------
// A tile that names an area takes its status from the area; the others carry their own word.
const differences = [
  { icon: 'shield', title: 'Every Organization is walled off', area: 'Organizations and isolation', link: '/concepts/tenancy',
    text: 'A row-level policy in the database keeps each Organization\'s rows from every other. No query can leave it out, and a test proves it for every table.' },
  { icon: 'record', title: 'Every action is on the record', area: 'Entry ledger', link: '/concepts/ledger',
    text: 'A change writes its ledger entry in the same transaction as the change. The record exists exactly when the change does, with no logging to remember.' },
  { icon: 'branch', title: 'Pipelines and libraries live in Git', area: 'Shared library and extensions', link: '/concepts/next/library',
    text: 'A pipeline is a file at a commit. A shared library is used at an exact tag, stored once and never moved, so a re-run runs exactly what the first run ran.' },
  { icon: 'key', title: 'Secrets stay with you', area: 'Stations', link: '/concepts/next/stations',
    text: 'The platform holds references, not values. Your Station resolves each secret on your side, and the value never reaches the platform.' },
  { icon: 'package', title: 'Nothing fetched from third parties at run time', area: 'Shared library and extensions', link: '/architecture/library/extensions',
    text: 'Library versions and extensions are pulled in, scanned, approved and stored before they run. The platform has no path that downloads code while it works.' },
  { icon: 'lock', title: 'Checks a change cannot edit', area: 'Pipelines', link: '/concepts/protected-pipeline-definitions',
    text: 'Built for code written by people and by AI agents: a change that touches a protected pipeline or policy file is judged by the target branch\'s definitions and needs a Clearance.' },
  { icon: 'gift', title: 'Every feature free, self-hosted or hosted', status: 'Decided', link: '/open-decisions',
    text: 'There are no tiers and no feature behind a license key. The hosted service charges for usage only: storage and Flight minutes, at visible limits.' },
].map((d) => ({ ...d, status: d.area ? statusOf(d.area) : d.status }))

// ---- Reader paths: the three audiences ----------------------------------------------------------------------------
const paths = [
  { icon: 'compass', who: 'Deciding', title: 'Is this for us?', text: 'What Launchway is, who it is for, what it guarantees and how far it is built.',
    links: [{ text: 'Overview', to: '/overview/' }, { text: 'Roadmap', to: '/roadmap' }, { text: 'Open decisions', to: '/open-decisions' }] },
  { icon: 'book', who: 'Using', title: 'How do I do it?', text: 'Task-first guides for running the server, pipelines, the shared library and Git hosting.',
    links: [{ text: 'Guides', to: '/guide/' }, { text: 'Reference', to: '/reference/' }, { text: 'Glossary', to: '/glossary' }] },
  { icon: 'code', who: 'Contributing', title: 'How is it built?', text: 'The design part by part, and the rules a change must pass before it merges.',
    links: [{ text: 'Design', to: '/design/' }, { text: 'Contributing', to: '/development/' }, { text: 'Gates', to: '/gates' }] },
]
</script>

<template>
  <div class="lw-landing">
    <section class="lw-hero" aria-labelledby="lw-hero-title">
      <div class="lw-hero-text">
        <p class="lw-eyebrow">Open source · Every feature free · Built in the open</p>
        <h1 id="lw-hero-title">Git hosting, pipelines and delivery in <em>one platform</em>.</h1>
        <p class="lw-tagline">Every Organization walled off. Every action on the record.</p>
        <p class="lw-lead">
          One developer starts with no setup. An enterprise adds rules, Clearances and audits. Both write the same pipeline:
          an enterprise adds layers on top, never a different format. Run it yourself or use the hosted service; the product is the same.
        </p>
        <div class="lw-actions">
          <a class="lw-button primary" :href="page('/overview/')">Understand it</a>
          <a class="lw-button" :href="page('/guide/')">Use it</a>
          <a class="lw-button" :href="page('/design/')">Read the design</a>
          <a class="lw-button" :href="page('/roadmap')">Roadmap</a>
        </div>
      </div>

      <figure class="lw-flow" aria-labelledby="lw-flow-caption">
        <ol class="lw-track" :style="{ '--n': stages.length }">
          <li v-for="(s, i) in stages" :key="s.label" class="lw-node" :class="chipOf(s.status)" :data-on="active === i">
            <a :href="page(s.link)" @mouseenter="active = i" @mouseleave="active = -1" @focus="active = i" @blur="active = -1">
              <span class="lw-dot" aria-hidden="true">{{ i + 1 }}</span>
              <span class="lw-stage">{{ s.label }}</span>
              <span class="chip" :class="chipOf(s.status)">{{ labelOf(s.status) }}</span>
            </a>
            <span class="lw-cap">{{ s.note }}</span>
          </li>
          <li class="lw-pulse" aria-hidden="true"></li>
        </ol>
        <figcaption id="lw-flow-caption" class="lw-flow-note" aria-live="polite">
          <template v-if="active >= 0"><strong>{{ stages[active].label }}, {{ stages[active].area }}.</strong> {{ stages[active].note }}</template>
          <template v-else>The path of a change. Each stage is a part of the platform and shows whether it is built. Hover or tab through the stages.</template>
        </figcaption>
      </figure>
    </section>

    <section class="lw-strip" aria-label="Status of the platform's parts">
      <div v-for="c in counts" :key="c.status" class="lw-count">
        <span class="lw-num">{{ c.n }}</span>
        <span class="chip" :class="chipOf(c.status)">{{ c.title }}</span>
      </div>
      <p class="lw-strip-note">of {{ total }} parts, counted from the <a :href="page('/concepts/')">Concepts table</a>. A page never describes a planned part as working.</p>
    </section>

    <section class="lw-section" aria-labelledby="lw-diff">
      <h2 id="lw-diff">What makes it different</h2>
      <p class="lw-legend">
        <span class="chip merged">Built</span> on the main branch ·
        <span class="chip building">Building</span> in progress ·
        <span class="chip planned">Planned</span> specified, not built
      </p>
      <div class="lw-tiles">
        <a v-for="d in differences" :key="d.title" class="lw-tile" :href="page(d.link)">
          <span class="lw-tile-top"><svg class="lw-icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path v-for="seg in icons[d.icon]" :key="seg" :d="seg" /></svg><span class="chip" :class="chipOf(d.status)">{{ labelOf(d.status) }}</span></span>
          <h3>{{ d.title }}</h3>
          <p>{{ d.text }}</p>
        </a>
      </div>
    </section>

    <section class="lw-section alt" aria-labelledby="lw-start">
      <h2 id="lw-start">Start where you are</h2>
      <div class="lw-tiles lw-paths">
        <div v-for="p in paths" :key="p.who" class="lw-path">
          <svg class="lw-icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path v-for="seg in icons[p.icon]" :key="seg" :d="seg" /></svg>
          <p class="lw-who">{{ p.who }}</p>
          <h3>{{ p.title }}</h3>
          <p>{{ p.text }}</p>
          <ul>
            <li v-for="l in p.links" :key="l.to"><a :href="page(l.to)">{{ l.text }}</a></li>
          </ul>
        </div>
      </div>
    </section>

    <section class="lw-section" aria-labelledby="lw-shape">
      <h2 id="lw-shape">How it fits together</h2>
      <p class="lw-note">The server plans, stores and records. Only your Station touches your systems, and it opens every connection itself.</p>
      <figure class="diagram lw-diagram">
        <img class="dia-light" :src="withBase('/diagrams/c1202bce7f889e6e.light.svg')" alt="People, AI agents and Git events reach the Launchway server, which holds Git hosting, pipelines, the shared library and records; a Station on the customer's side connects out to it, claims steps and reaches the customer's secrets, registries and environments.">
        <img class="dia-dark" :src="withBase('/diagrams/c1202bce7f889e6e.dark.svg')" alt="People, AI agents and Git events reach the Launchway server, which holds Git hosting, pipelines, the shared library and records; a Station on the customer's side connects out to it, claims steps and reaches the customer's secrets, registries and environments.">
      </figure>
    </section>

    <section class="lw-section alt" aria-labelledby="lw-status">
      <h2 id="lw-status">Where it stands</h2>
      <p class="lw-note">Each page carries its status at the top. The table below is read from the Concepts page, so there is one list.</p>
      <div class="lw-status">
        <div v-for="c in columns" :key="c.status" class="lw-col">
          <h3><span class="chip" :class="chipOf(c.status)">{{ c.title }}</span></h3>
          <p class="lw-col-note">{{ c.note }}</p>
          <ul>
            <li v-for="a in inColumn(c.status)" :key="a.name"><a :href="page('/concepts/' + a.link)">{{ a.name }}</a></li>
          </ul>
        </div>
      </div>
      <p class="lw-more"><a :href="page('/roadmap')">Read the roadmap</a>: this week's work and the order of what comes next.</p>
    </section>

    <footer class="lw-footer">
      <div>
        <strong>Launchway</strong>
        <p>Git hosting, pipelines and delivery in one platform. Open source, every feature free.</p>
      </div>
      <nav aria-label="Project links">
        <a :href="page('/roadmap')">Roadmap</a>
        <a :href="page('/reference/feature-ledger')">Feature ledger</a>
        <a :href="page('/open-decisions')">Open decisions</a>
        <a :href="page('/development/')">Contributing</a>
        <a :href="page('/contributing/licensing')">License</a>
        <a href="https://github.com/JK-Magic-Creations/launchway">Repository</a>
      </nav>
    </footer>
  </div>
</template>

<style scoped>
.lw-landing { max-width: 1152px; margin: 0 auto; padding: 32px 24px 72px; }
a { text-decoration: none; }

/* Hero */
.lw-hero { position: relative; display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.1fr); gap: 40px; align-items: center; padding: 24px 0 40px; }
.lw-eyebrow { color: var(--vp-c-text-2); font-size: 14px; font-weight: 600; letter-spacing: .02em; margin: 0 0 12px; }
.lw-hero h1 { font-size: 42px; line-height: 1.12; font-weight: 700; letter-spacing: -0.02em; margin: 0 0 12px; color: var(--vp-c-text-1); }
.lw-tagline { font-size: 20px; line-height: 1.4; font-weight: 600; margin: 0 0 14px; color: var(--vp-c-brand-1); }
.lw-lead { font-size: 17px; line-height: 1.65; color: var(--vp-c-text-2); margin: 0 0 24px; max-width: 40em; }
.lw-actions { display: flex; flex-wrap: wrap; gap: 10px; }
.lw-button { display: inline-block; padding: 9px 20px; border-radius: 20px; border: 1px solid var(--vp-c-border); color: var(--vp-c-text-1); font-weight: 600; font-size: 14px; background: var(--vp-c-bg-soft); transition: border-color .2s, background .2s; }
.lw-button:hover { border-color: var(--vp-c-brand-1); }
.lw-button.primary { background: var(--lw-btn-bg); border-color: var(--lw-btn-bg); color: #fff; }
.lw-button.primary:hover { background: var(--vp-c-brand-2); border-color: var(--vp-c-brand-2); }
.lw-landing { --lw-btn-bg: #2f5bd3; }
:global(.dark) .lw-landing { --lw-btn-bg: #3558c8; }
.lw-button:focus-visible, .lw-tile:focus-visible, .lw-node a:focus-visible, .lw-landing a:focus-visible { outline: 3px solid var(--vp-c-brand-1); outline-offset: 3px; border-radius: 6px; }

/* The flow: an ordered list laid out along a track; a pulse travels along it. */
.lw-flow { margin: 0; background: var(--vp-c-bg-soft); border: 1px solid var(--vp-c-divider); border-radius: 16px; padding: 32px 12px 16px; box-shadow: 0 20px 60px rgba(47, 91, 211, .18); }
.lw-track { list-style: none; margin: 0; padding: 0; position: relative; display: grid; grid-template-columns: repeat(var(--n), 1fr); }
.lw-track::before { content: ''; position: absolute; left: calc(50% / var(--n)); right: calc(50% / var(--n)); top: 26px; height: 4px; border-radius: 2px; background: var(--vp-c-divider); }
.lw-node { position: relative; text-align: center; margin: 0; padding: 0 2px; }
.lw-node a { display: flex; flex-direction: column; align-items: center; gap: 6px; color: var(--vp-c-text-1); position: relative; }
.lw-dot { width: 56px; height: 56px; border-radius: 50%; display: grid; place-items: center; font-weight: 700; font-size: 18px; background: var(--vp-c-bg); border: 3px solid var(--vp-c-brand-1); color: var(--vp-c-text-1); transition: transform .2s, background .2s; position: relative; z-index: 1; }
.lw-node.building .lw-dot { border-style: dotted; }
.lw-node.planned .lw-dot { border-style: dashed; border-color: var(--vp-c-text-3); }
.lw-node[data-on='true'] .lw-dot, .lw-node a:hover .lw-dot { background: var(--vp-c-brand-soft); transform: scale(1.1); }
.lw-stage { font-weight: 600; font-size: 14px; }
.lw-node .chip { font-size: 11px; padding: 0 7px; }
.lw-cap { display: none; }
.lw-pulse { position: absolute; top: 22px; left: calc(50% / var(--n)); width: 12px; height: 12px; margin: 0; border-radius: 50%; background: var(--vp-c-brand-1); box-shadow: 0 0 0 4px var(--vp-c-brand-soft), 0 0 18px 6px var(--vp-c-brand-1); animation: lw-run 5s ease-in-out infinite; z-index: 0; }
@keyframes lw-run { 0% { left: calc(50% / var(--n)); opacity: 0; } 8% { opacity: 1; } 92% { opacity: 1; } 100% { left: calc(100% - 50% / var(--n)); opacity: 0; } }
.lw-flow-note { min-height: 4.2em; padding: 14px 12px 0; font-size: 14px; line-height: 1.55; color: var(--vp-c-text-2); text-align: center; }
@media (prefers-reduced-motion: reduce) { .lw-pulse { animation: none; display: none; } .lw-dot { transition: none; } .lw-tile, .lw-button { transition: none; } }

/* Status strip */
.lw-strip { display: flex; flex-wrap: wrap; align-items: center; gap: 12px 32px; padding: 18px 22px; border: 1px solid var(--vp-c-divider); border-radius: 14px; background: var(--vp-c-bg-soft); margin-bottom: 8px; }
.lw-count { display: flex; align-items: center; gap: 10px; }
.lw-num { font-size: 32px; font-weight: 700; line-height: 1; color: var(--vp-c-text-1); font-variant-numeric: tabular-nums; }
.lw-strip-note { margin: 0; font-size: 14px; color: var(--vp-c-text-2); flex: 1 1 260px; }
.lw-strip-note a { color: var(--vp-c-brand-1); text-decoration: underline; }

/* Sections and tiles */
.lw-section { padding: 36px 0 0; border-top: 1px solid var(--vp-c-divider); margin-top: 32px; }
.lw-section h2 { font-size: 26px; font-weight: 700; margin: 0 0 12px; color: var(--vp-c-text-1); border: 0; padding: 0; letter-spacing: -0.01em; }
.lw-note { color: var(--vp-c-text-2); margin: 0 0 16px; max-width: 46em; }
.lw-legend { color: var(--vp-c-text-2); font-size: 14px; margin: 0 0 20px; line-height: 2; }
.lw-tiles { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 16px; margin-bottom: 12px; }
.lw-tile, .lw-path { display: block; padding: 18px 20px; border: 1px solid var(--vp-c-divider); border-radius: 14px; background: var(--vp-c-bg-soft); color: inherit; transition: border-color .2s, transform .2s, box-shadow .2s; }
.lw-tile:hover { border-color: var(--vp-c-brand-1); transform: translateY(-2px); box-shadow: 0 8px 24px rgba(47, 91, 211, .12); }
.lw-tile h3, .lw-path h3 { margin: 10px 0 6px; font-size: 17px; font-weight: 600; color: var(--vp-c-text-1); }
.lw-tile p, .lw-path p { margin: 0; font-size: 14px; line-height: 1.6; color: var(--vp-c-text-2); }
@media (min-width: 961px) { .lw-tiles:not(.lw-paths) > .lw-tile:last-child:nth-child(3n+1) { grid-column: 1 / -1; } }
.lw-path { border-top: 4px solid var(--vp-c-brand-1); }
.lw-who { font-size: 12px !important; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; color: var(--vp-c-brand-1) !important; }
.lw-path h3 { margin-top: 6px; font-size: 19px; }
.lw-path ul { list-style: none; margin: 14px 0 0; padding: 0; display: flex; flex-wrap: wrap; gap: 8px 16px; }
.lw-path li { font-size: 14px; font-weight: 600; margin: 0; }
.lw-path li a { color: var(--vp-c-brand-1); }
.lw-path li a:hover { text-decoration: underline; }

.lw-more { margin-top: 16px; }
.lw-more a { color: var(--vp-c-brand-1); text-decoration: underline; }
.lw-status { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 16px; }
.lw-col { padding: 16px 18px; border: 1px solid var(--vp-c-divider); border-radius: 14px; }
.lw-col h3 { margin: 0 0 6px; font-size: 17px; font-weight: 600; }
.lw-col-note { margin: 0 0 8px; font-size: 13px; color: var(--vp-c-text-2); }
.lw-col ul { margin: 0; padding-left: 18px; line-height: 1.8; font-size: 15px; }
.lw-col a { color: var(--vp-c-brand-1); }
.lw-col a:hover { text-decoration: underline; }

/* Responsive: the track turns vertical on narrow screens and every stage shows its own caption. */
@media (max-width: 960px) {
  .lw-hero { grid-template-columns: minmax(0, 1fr); gap: 28px; }
  .lw-tiles, .lw-status { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
@media (max-width: 640px) {
  .lw-landing { padding: 16px 16px 48px; }
  .lw-hero { padding-top: 8px; }
  .lw-hero h1 { font-size: 30px; }
  .lw-tagline { font-size: 18px; }
  .lw-lead { font-size: 16px; }
  .lw-tiles, .lw-status { grid-template-columns: minmax(0, 1fr); }
  .lw-flow { padding: 20px 14px 8px; }
  .lw-track { grid-template-columns: 1fr; gap: 14px; }
  .lw-track::before { left: 26px; right: auto; top: 28px; bottom: 28px; width: 4px; height: auto; }
  .lw-node { text-align: left; padding: 0; }
  .lw-node a { flex-direction: row; align-items: center; gap: 12px; }
  .lw-cap { display: block; margin: 4px 0 0 68px; font-size: 13px; line-height: 1.5; color: var(--vp-c-text-2); }
  .lw-pulse { left: 22px; top: 22px; animation-name: lw-run-v; }
  .lw-flow-note { display: none; }
  .lw-strip { padding: 16px; }
}
@keyframes lw-run-v { 0% { top: 22px; opacity: 0; } 8% { opacity: 1; } 92% { opacity: 1; } 100% { top: calc(100% - 34px); opacity: 0; } }

/* Hero presence: a grid and a soft glow behind the flow card, drawn in CSS only. */
.lw-hero > * { position: relative; z-index: 1; }
.lw-hero::before { content: ''; position: absolute; z-index: 0; inset: -32px -48px 0; pointer-events: none;
  background-image: linear-gradient(var(--lw-grid) 1px, transparent 1px), linear-gradient(90deg, var(--lw-grid) 1px, transparent 1px);
  background-size: 36px 36px; -webkit-mask-image: radial-gradient(ellipse at 70% 40%, #000 0%, transparent 70%); mask-image: radial-gradient(ellipse at 70% 40%, #000 0%, transparent 70%); }
.lw-hero::after { content: ''; position: absolute; z-index: 0; right: -6%; top: -10%; width: 60%; height: 120%; pointer-events: none;
  background: radial-gradient(closest-side, var(--lw-glow), transparent); }
.lw-landing { --lw-grid: rgba(47, 91, 211, .09); --lw-glow: rgba(47, 91, 211, .20); --lw-alt: rgba(47, 91, 211, .045); }
:global(.dark) .lw-landing { --lw-grid: rgba(138, 168, 255, .09); --lw-glow: rgba(59, 103, 224, .30); --lw-alt: rgba(138, 168, 255, .05); }
.lw-hero h1 { color: var(--vp-c-text-1); }
.lw-hero h1 em { font-style: normal; color: var(--vp-c-brand-1); }

/* Icons */
.lw-icon { width: 28px; height: 28px; fill: none; stroke: var(--vp-c-brand-1); stroke-width: 1.75; stroke-linecap: round; stroke-linejoin: round; flex: none; }
.lw-tile-top { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.lw-tile-top .lw-icon, .lw-path > .lw-icon { padding: 8px; width: 44px; height: 44px; box-sizing: border-box; border-radius: 12px; background: var(--vp-c-brand-soft); }
.lw-path > .lw-icon { margin-bottom: 10px; }

/* Rhythm: alternate sections sit on a soft band that runs edge to edge. */
.lw-landing { overflow-x: clip; }
.lw-section.alt { position: relative; border-top: 0; padding-bottom: 24px; isolation: isolate; }
.lw-section.alt::before { content: ''; position: absolute; z-index: -1; top: 0; bottom: 0; left: 50%; width: 100vw; transform: translateX(-50%); background: var(--lw-alt); }

/* Diagram: readable on phones by scrolling sideways inside its own box. */
.lw-diagram { overflow-x: auto; border: 1px solid var(--vp-c-divider); border-radius: 14px; padding: 12px; background: var(--vp-c-bg); }
.lw-diagram img { min-width: 640px; display: block; margin: 0 auto; }

/* Footer */
.lw-footer { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 20px 40px; margin-top: 56px; padding-top: 28px; border-top: 1px solid var(--vp-c-divider); }
.lw-footer p { margin: 4px 0 0; font-size: 14px; color: var(--vp-c-text-2); max-width: 26em; }
.lw-footer nav { display: flex; flex-wrap: wrap; gap: 8px 22px; align-items: flex-start; }
.lw-footer nav a { font-size: 14px; font-weight: 600; color: var(--vp-c-brand-1); }
.lw-footer nav a:hover { text-decoration: underline; }

/* Entrance and hover motion, only when the reader has not asked for less. */
@media (prefers-reduced-motion: no-preference) {
  .lw-hero-text, .lw-flow, .lw-tile, .lw-path, .lw-col, .lw-strip { animation: lw-rise .6s ease backwards; }
  .lw-flow { animation-delay: .1s; }
  .lw-tile:nth-child(3n+2), .lw-path:nth-child(2) { animation-delay: .06s; }
  .lw-tile:nth-child(3n), .lw-path:nth-child(3) { animation-delay: .12s; }
  .lw-tile:hover .lw-icon { transform: scale(1.08) rotate(-3deg); }
  .lw-icon { transition: transform .25s; }
}
@keyframes lw-rise { from { opacity: 0; transform: translateY(14px); } to { opacity: 1; transform: none; } }
@media (max-width: 640px) { .lw-hero::before { inset: -16px -16px 0; } .lw-diagram img { min-width: 820px; } }
</style>
