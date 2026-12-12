<script setup lang="ts">
import { withBase } from 'vitepress'
import { data as areas } from '../areas.data'

const page = (path: string) => (path.endsWith('/') ? withBase(path) : withBase(path + '.html'))
const chip = (s: string) => (s === 'Exists' ? 'merged' : s === 'Next' ? 'planned' : 'building')

const levels = [
  { name: 'Concepts', text: 'What a part is for, its model, what it guarantees and under which conditions.', example: 'Organizations and isolation', link: '/concepts/tenancy' },
  { name: 'Architecture', text: 'How it works: invariants, mechanism, failure modes, trade-offs.', example: 'Leases and fencing', link: '/architecture/jobs/leases-and-fencing' },
  { name: 'Internals', text: 'The algorithm, the SQL, the locks and the tests.', example: 'The claim path', link: '/internals/jobs/claim-path' },
  { name: 'Reference', text: 'Exact values, one row per identifier.', example: 'Limits', link: '/reference/limits' },
]
const roles = [
  { who: 'Evaluate the design', links: [['Design principles', '/concepts/principles'], ['Security model', '/concepts/security-model'], ['Scale model', '/concepts/scale-model'], ['Roadmap', '/roadmap']] },
  { who: 'Understand a part in depth', links: [['Concepts', '/concepts/'], ['Architecture', '/architecture/'], ['Internals', '/internals/'], ['Glossary', '/glossary']] },
  { who: 'Configure the parts that exist (no server runs on the main branch)', links: [['Configuration', '/reference/configuration'], ['Limits', '/reference/limits'], ['Errors', '/reference/errors'], ['Schema', '/reference/schema'], ['Organization lifecycle', '/architecture/tenancy/lifecycle']] },
  { who: 'Contribute to the code', links: [['Developing Launchway', '/development/']] },
]
</script>

<template>
  <div class="lw-landing">
    <section class="lw-hero" aria-labelledby="lw-hero-title">
      <h1 id="lw-hero-title">Launchway</h1>
      <p class="lw-lead">
        Launchway is a build and delivery platform: code hosting, pipelines and delivery, with Organizations isolated from each other. Keeping a record of every change as a side effect is a design principle; records are next.
        On the main branch are Organizations and their isolation, the data layer, the expression language and the job queue; the API and the web application are in development.
        Pipelines and Flights, Stations, storage placement, records, identity and access, modules (the migration part is built) and delivery are next.
      </p>
    </section>

    <section class="lw-section" aria-labelledby="lw-levels">
      <h2 id="lw-levels">Levels</h2>
      <div class="lw-tiles">
        <a v-for="l in levels" :key="l.name" class="lw-tile" :href="page(l.link)">
          <h3>{{ l.name }}</h3>
          <p>{{ l.text }}</p>
          <p class="lw-eg">Example: {{ l.example }}</p>
        </a>
      </div>
      <p><a :href="page('/how-to-read')">How to read these docs</a></p>
    </section>

    <section class="lw-section" aria-labelledby="lw-areas">
      <h2 id="lw-areas">Areas</h2>
      <div class="lw-tiles">
        <a v-for="a in areas" :key="a.name" class="lw-tile" :href="page('/concepts/' + a.link)">
          <span class="chip" :class="chip(a.status)">{{ a.status }}</span>
          <h3>{{ a.name }}</h3>
          <p>{{ a.sentence }}</p>
        </a>
      </div>
    </section>

    <section class="lw-section" aria-labelledby="lw-start">
      <h2 id="lw-start">Where to start</h2>
      <ul class="lw-roles">
        <li v-for="r in roles" :key="r.who">
          <strong>{{ r.who }}:</strong>
          <template v-for="(l, i) in r.links" :key="l[1]"><template v-if="i > 0">, </template><a :href="page(l[1])">{{ l[0] }}</a></template>
        </li>
      </ul>
    </section>

    <section class="lw-section" aria-labelledby="lw-next">
      <h2 id="lw-next">Now and next</h2>
      <p>The <a :href="page('/roadmap')">roadmap</a> lists each area with its status and what is next.</p>
    </section>
  </div>
</template>

<style scoped>
.lw-landing { max-width: 1152px; margin: 0 auto; padding: 32px 24px 64px; }
.lw-hero h1 { font-size: 40px; line-height: 1.15; font-weight: 700; letter-spacing: -0.02em; margin: 0 0 16px; color: var(--vp-c-text-1); }
.lw-lead { font-size: 18px; line-height: 1.6; color: var(--vp-c-text-2); margin: 0 0 16px; max-width: 46em; }
.lw-section { padding: 32px 0 0; border-top: 1px solid var(--vp-c-divider); margin-top: 24px; }
.lw-section h2 { font-size: 24px; font-weight: 700; margin: 0 0 12px; color: var(--vp-c-text-1); border: 0; padding: 0; }
.lw-tiles { display: grid; grid-template-columns: repeat(3, 1fr); gap: 16px; margin-bottom: 12px; }
.lw-tile { display: block; padding: 16px 18px; border: 1px solid var(--vp-c-divider); border-radius: 12px; background: var(--vp-c-bg-soft); color: inherit; text-decoration: none; transition: border-color .2s; }
.lw-tile:hover { border-color: var(--vp-c-brand-1); }
.lw-tile:focus-visible { outline: 2px solid var(--vp-c-brand-1); outline-offset: 3px; }
.lw-tile h3 { margin: 8px 0 6px; font-size: 17px; font-weight: 600; color: var(--vp-c-text-1); }
.lw-tile p { margin: 0; font-size: 14px; line-height: 1.55; color: var(--vp-c-text-2); }
.lw-tile .lw-eg { margin-top: 6px; }
.lw-roles { line-height: 1.8; }
@media (max-width: 960px) { .lw-tiles { grid-template-columns: repeat(2, 1fr); } }
@media (max-width: 600px) { .lw-landing { padding: 16px 16px 48px; } .lw-hero h1 { font-size: 30px; } .lw-tiles { grid-template-columns: 1fr; } }
</style>
