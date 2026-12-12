<script setup lang="ts">
import { withBase } from 'vitepress'
import { ref } from 'vue'

const page = (path: string) => (path.endsWith('/') ? withBase(path) : withBase(path + '.html'))

// The parts that exist or are being built, in the order they were made. The status of each is honest.
const flow = [
  { id: 'gates', label: 'Gates', note: 'Inspections every change must pass, and a judge that protects them. Built.', status: 'built' },
  { id: 'data', label: 'Data', note: 'How information is stored safely. Built.', status: 'built' },
  { id: 'wall', label: 'Wall', note: 'Keeps each customer\'s information apart. In review.', status: 'partial' },
  { id: 'cel', label: 'Rules', note: 'A safe way to write conditions. In review.', status: 'partial' },
  { id: 'jobs', label: 'Jobs', note: 'A fair queue for background work. In review.', status: 'partial' },
  { id: 'web', label: 'Screens', note: 'The first code-hosting screens, on made-up data. Being built.', status: 'partial' },
]
const active = ref(-1)

type Tile = { title: string; text: string; link: string; status: 'built' | 'review' | 'building' | 'next' }
const tiles: Tile[] = [
  { title: 'Quality gates and a judge', text: 'The inspections every change must pass, and a rulebook the builder cannot edit.', link: '/learn/gates-and-the-judge', status: 'built' },
  { title: 'The data layer', text: 'Pre-printed forms for every question asked of the database, and three keys with different powers.', link: '/learn/the-data-layer', status: 'built' },
  { title: 'The wall between Organizations', text: 'Separate locked offices in one building: one customer can never see another\'s data.', link: '/learn/organizations-and-the-wall', status: 'review' },
  { title: 'The expression language', text: 'A calculator that can only do safe sums, with a meter on how much work one sum costs.', link: '/learn/the-expression-language', status: 'review' },
  { title: 'The job queue', text: 'A fair counter where one customer with a hundred errands cannot hold up everyone.', link: '/learn/the-job-queue', status: 'review' },
  { title: 'Code-hosting screens', text: 'Repositories, branches, commits and pull requests, and a home page of cards you can rearrange.', link: '/learn/code-hosting-screens', status: 'building' },
]
const chip = (s: string) => (s === 'built' ? 'available' : s === 'next' ? 'planned' : 'progress')
const label = (s: string) => ({ built: 'Built', review: 'In review', building: 'Being built', next: 'Next' } as Record<string, string>)[s]
</script>

<template>
  <div class="lw-landing">
    <section class="lw-hero" aria-labelledby="lw-hero-title">
      <div class="lw-hero-text">
        <p class="lw-eyebrow">Open source · AGPL-3.0 · early rebuild</p>
        <h1 id="lw-hero-title">A build and delivery platform, rebuilt from the foundation.</h1>
        <p class="lw-lead">
          Launchway is meant to be one build and delivery platform: Git hosting, pipelines, shared libraries and
          templates, modules and extensions, and artifact and container storage. You will be able to self-host it on
          Kubernetes or use it as a service. Every feature will be free to everyone, and the paid part is support.
        </p>
        <p class="lw-honest"><strong>This is an early rebuild. Nothing here is usable yet.</strong>
          The foundation exists. The features do not. <a :href="page('/start/status')">See exactly what exists.</a></p>
        <div class="lw-actions">
          <a class="lw-btn lw-btn-primary" :href="page('/learn/')">Start here</a>
          <a class="lw-btn" :href="page('/start/status')">Status</a>
          <a class="lw-btn" :href="page('/roadmap')">Roadmap</a>
          <a class="lw-btn" :href="page('/glossary')">Glossary</a>
        </div>
      </div>

      <figure class="lw-flow" aria-labelledby="lw-flow-caption">
        <svg viewBox="0 64 640 112" role="img" aria-labelledby="lw-flow-title lw-flow-desc">
          <title id="lw-flow-title">The parts that exist or are being built</title>
          <desc id="lw-flow-desc">Gates, data, the wall, rules, jobs and screens. Two are built, three are in review and one is being built.</desc>
          <path class="lw-track" d="M 40 105 H 600" />
          <path class="lw-pulse" d="M 40 105 H 600" />
          <g v-for="(s, i) in flow" :key="s.id" :transform="`translate(${40 + i * 112}, 105)`"
             class="lw-node" :class="[s.status, { on: active === i }]" tabindex="0" :aria-label="`${s.label}: ${s.note}`"
             @mouseenter="active = i" @mouseleave="active = -1" @focus="active = i" @blur="active = -1">
            <circle r="24" />
            <text class="lw-node-num" dy="5">{{ i + 1 }}</text>
            <text class="lw-node-label" y="50">{{ s.label }}</text>
          </g>
        </svg>
        <figcaption id="lw-flow-caption" class="lw-flow-note" aria-live="polite">
          <template v-if="active >= 0"><strong>{{ flow[active].label }}.</strong> {{ flow[active].note }}</template>
          <template v-else>The parts, in the order they were made. Hover or tab through them.</template>
        </figcaption>
      </figure>
    </section>

    <section class="lw-section" aria-labelledby="lw-features">
      <h2 id="lw-features">What exists, and what is being built</h2>
      <p class="lw-legend">
        <span class="lw-chip available">Built</span> on the main branch ·
        <span class="lw-chip progress">In review</span> written, on a branch ·
        <span class="lw-chip progress">Being built</span> being written now ·
        <span class="lw-chip planned">Next</span> nothing written yet
      </p>
      <div class="lw-tiles">
        <a v-for="t in tiles" :key="t.title" class="lw-tile" :href="page(t.link)">
          <span class="lw-chip" :class="chip(t.status)">{{ label(t.status) }}</span>
          <h3>{{ t.title }}</h3>
          <p>{{ t.text }}</p>
        </a>
      </div>
    </section>

    <section class="lw-section" aria-labelledby="lw-next">
      <h2 id="lw-next">What comes next</h2>
      <p>The kernel is finished first, then Git hosting with pull requests as the first usable module. The earlier
        version's features are being rebuilt on this foundation, and the <a :href="page('/roadmap')">roadmap</a> grows as
        each part lands.</p>
    </section>
  </div>
</template>

<style scoped>
.lw-landing { max-width: 1152px; margin: 0 auto; padding: 32px 24px 64px; }
.lw-hero { display: grid; grid-template-columns: 1.05fr 1fr; gap: 40px; align-items: center; padding: 24px 0 40px; }
.lw-eyebrow { color: var(--vp-c-text-2); font-size: 14px; margin: 0 0 8px; }
.lw-hero h1 { font-size: 40px; line-height: 1.15; font-weight: 700; letter-spacing: -0.02em; margin: 0 0 16px; color: var(--vp-c-text-1); }
.lw-lead { font-size: 18px; line-height: 1.6; color: var(--vp-c-text-2); margin: 0 0 16px; }
.lw-honest { border-left: 4px solid var(--vp-c-warning-1); padding: 6px 14px; margin: 0 0 24px; background: var(--vp-c-bg-soft); border-radius: 0 8px 8px 0; font-size: 15px; }
.lw-actions { display: flex; flex-wrap: wrap; gap: 10px; }
.lw-btn { display: inline-block; padding: 8px 18px; border-radius: 20px; border: 1px solid var(--vp-c-border); color: var(--vp-c-text-1); font-weight: 600; font-size: 14px; text-decoration: none; background: var(--vp-c-bg-soft); transition: border-color .2s, background .2s; }
.lw-btn:hover { border-color: var(--vp-c-brand-1); }
.lw-btn-primary { background: var(--vp-c-brand-3); border-color: var(--vp-c-brand-3); color: var(--vp-c-white); }
.lw-btn-primary:hover { background: var(--vp-c-brand-2); }
.lw-btn:focus-visible, .lw-tile:focus-visible, .lw-node:focus-visible { outline: 2px solid var(--vp-c-brand-1); outline-offset: 3px; }

.lw-flow { margin: 0; background: var(--vp-c-bg-soft); border: 1px solid var(--vp-c-divider); border-radius: 12px; padding: 16px 8px 12px; }
.lw-flow svg { width: 100%; height: auto; display: block; }
.lw-track { stroke: var(--vp-c-divider); stroke-width: 4; fill: none; stroke-linecap: round; }
.lw-pulse { stroke: var(--vp-c-brand-1); stroke-width: 4; fill: none; stroke-linecap: round; stroke-dasharray: 60 600; animation: lw-run 4.5s linear infinite; }
@keyframes lw-run { from { stroke-dashoffset: 60; } to { stroke-dashoffset: -600; } }
.lw-node { cursor: default; outline: none; }
.lw-node circle { fill: var(--vp-c-bg); stroke: var(--vp-c-brand-1); stroke-width: 3; transition: transform .2s; }
.lw-node.designed circle { stroke-dasharray: 6 4; stroke: var(--vp-c-text-3); }
.lw-node.partial circle { stroke: var(--vp-c-warning-1); }
.lw-node.on circle { fill: var(--vp-c-brand-soft); transform: scale(1.12); }
.lw-node-num { text-anchor: middle; font-weight: 700; font-size: 17px; fill: var(--vp-c-text-1); }
.lw-node-label { text-anchor: middle; font-size: 17px; font-weight: 600; fill: var(--vp-c-text-1); }
.lw-flow-note { min-height: 3em; padding: 4px 12px 0; font-size: 14px; color: var(--vp-c-text-2); text-align: center; }
@media (prefers-reduced-motion: reduce) { .lw-pulse { animation: none; stroke-dasharray: none; opacity: .5; } }

.lw-section { padding: 40px 0 0; border-top: 1px solid var(--vp-c-divider); margin-top: 24px; }
.lw-section h2 { font-size: 26px; font-weight: 700; margin: 0 0 12px; color: var(--vp-c-text-1); border: 0; padding: 0; }
.lw-legend { color: var(--vp-c-text-2); font-size: 14px; margin: 0 0 20px; }
.lw-tiles { display: grid; grid-template-columns: repeat(3, 1fr); gap: 16px; }
.lw-tile { display: block; padding: 18px 20px; border: 1px solid var(--vp-c-divider); border-radius: 12px; background: var(--vp-c-bg-soft); color: inherit; text-decoration: none; transition: border-color .2s; }
.lw-tile:hover { border-color: var(--vp-c-brand-1); }
.lw-tile h3 { margin: 8px 0 6px; font-size: 17px; font-weight: 600; color: var(--vp-c-text-1); }
.lw-tile p { margin: 0; font-size: 14px; line-height: 1.55; color: var(--vp-c-text-2); }
.lw-chip { display: inline-block; font-size: 12px; font-weight: 600; padding: 1px 9px; border-radius: 10px; border: 1px solid; }
.lw-chip.available { color: var(--vp-c-green-1, #18794e); border-color: currentColor; }
.lw-chip.progress { color: var(--vp-c-warning-1); border-color: currentColor; }
.lw-chip.planned { color: var(--vp-c-text-2); border-color: currentColor; border-style: dashed; }
@media (max-width: 960px) { .lw-hero { grid-template-columns: 1fr; } .lw-tiles { grid-template-columns: repeat(2, 1fr); } }
@media (max-width: 600px) { .lw-landing { padding: 16px 16px 48px; } .lw-hero h1 { font-size: 30px; } .lw-tiles { grid-template-columns: 1fr; } }
</style>
