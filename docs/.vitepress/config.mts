import { defineConfig } from 'vitepress'
import GithubSlugger from 'github-slugger'
import { createHash } from 'node:crypto'
import { existsSync, readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const docsDir = join(here, '..')

// Heading anchors in the common Markdown style, so a link like page.md#some-heading works
// both in the repository and on the site.
const slugger = new GithubSlugger()
const slugify = (s: string) => {
  slugger.reset()
  return slugger.slug(s)
}

// The path the site is served under: /launchway/.
const base = process.env.DOCS_BASE || '/launchway/'

const referenceItems = [
  { text: 'Overview', link: '/reference/' },
  { text: 'Internals', link: '/internals/' },
  { text: 'The gates and the judge', link: '/gates' },
  { text: 'Data conventions', link: '/data' },
  { text: 'Tenancy', link: '/tenancy' },
  { text: 'The tenancy API', link: '/reference/tenancy' },
  { text: 'The jobs API', link: '/reference/jobs' },
  { text: 'The expression language', link: '/reference/expressions' },
  { text: 'Repository layout', link: '/reference/repository-layout' },
  { text: 'Make targets', link: '/reference/make-targets' },
  { text: 'Vocabulary', link: '/reference/vocabulary' },
]

// A diagram is drawn once in light and once in dark by tools/render-diagrams.mjs, named by a hash of its source, and
// the page shows the drawing that fits the reader's theme. Nothing is drawn in the browser. A diagram without a drawing
// stops the build.
const diagramKey = (src: string) => createHash('sha256').update(src.trim()).digest('hex').slice(0, 16)
const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;')

export default defineConfig({
  title: 'Launchway',
  description: 'Launchway is a build and delivery platform: quality gates, a data layer, multi-tenancy, an expression language, a job queue and a web application.',
  lang: 'en-US',
  base,
  cleanUrls: false,
  lastUpdated: false,
  srcExclude: ['**/node_modules/**', 'README.md'],
  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: `${base}logo.svg` }],
    ['meta', { name: 'theme-color', content: '#2f5bd3' }],
  ],
  markdown: {
    anchor: { slugify },
    headers: { level: [2, 3], slugify } as any,
    theme: { light: 'github-light', dark: 'github-dark' },
    // CEL has no bundled grammar: a small one colors its strings, numbers and operators.
    languages: [
      {
        name: 'cel',
        scopeName: 'source.cel',
        patterns: [
          { name: 'string.quoted.cel', match: `'[^'\\n]*'|"[^"\\n]*"` },
          { name: 'constant.numeric.cel', match: '\\b\\d+(\\.\\d+)?u?\\b' },
          { name: 'keyword.operator.cel', match: '=>|&&|\\|\\||[!=<>]=?|\\?|:' },
          { name: 'constant.language.cel', match: '\\b(true|false|null)\\b' },
        ],
        repository: {},
      } as any,
    ],
    config(md) {
      const fence = md.renderer.rules.fence!
      md.renderer.rules.fence = (tokens, idx, options, env, self) => {
        const token = tokens[idx]
        if (token.info.trim() !== 'mermaid') return fence(tokens, idx, options, env, self)
        const key = diagramKey(token.content)
        const alt = /^\s*%% alt: (.+)$/m.exec(token.content)?.[1]
        if (!alt) throw new Error(`${env.relativePath}: a diagram needs a first line "%% alt: what it shows" for readers who cannot see it`)
        for (const t of ['light', 'dark']) {
          if (!existsSync(join(docsDir, 'public/diagrams', `${key}.${t}.svg`))) {
            throw new Error(`${env.relativePath}: a diagram has no drawing (${key}); run: npm run diagrams`)
          }
        }
        const src = (t: string) => `${base}diagrams/${key}.${t}.svg`
        return `<figure class="diagram"><img class="dia-light" :src="'${src('light')}'" alt="${esc(alt)}" loading="lazy"><img class="dia-dark" :src="'${src('dark')}'" alt="${esc(alt)}" loading="lazy"></figure>\n`
      }
    },
  },
  vite: {
    // The site must build without network access once dependencies are installed.
    build: { chunkSizeWarningLimit: 4000 },
    plugins: [
      {
        // The default theme can fetch a social-link icon from an icon service at run time. This
        // site has no social links, so it never does; the address is removed so that the built
        // site contains no outside address to load from at all.
        name: 'no-outside-icons',
        transform(code: string) {
          return code.includes('https://api.iconify.design/') ? code.replaceAll('https://api.iconify.design/', '/no-outside-icons/') : null
        },
      },
    ],
  },
  themeConfig: {
    logo: '/logo.svg',
    siteTitle: 'Launchway',
    search: { provider: 'local' },
    outline: { level: [2, 3] },
    nav: [
      { text: 'Concepts', link: '/concepts/' },
      { text: 'Architecture', link: '/architecture/' },
      { text: 'Internals', link: '/internals/' },
      { text: 'Reference', link: '/reference/' },
      { text: 'Development', link: '/development/' },
      { text: 'Roadmap', link: '/roadmap' },
      { text: 'Glossary', link: '/glossary' },
      { text: 'Contributing', link: '/contributing/' },
      { text: 'Security', link: '/contributing/security' },
    ],
    socialLinks: [{ icon: 'github', link: 'https://github.com/JK-Magic-Creations/launchway' }],
    sidebar: {
      '/concepts/': [{
        text: 'Concepts',
        items: [
          { text: 'Overview', link: '/concepts/' },
          { text: 'Design principles', link: '/concepts/principles' },
          { text: 'Quality gates and the judge', link: '/concepts/quality-gates' },
          { text: 'Data layer', link: '/concepts/data-layer' },
          { text: 'Multi-tenancy', link: '/concepts/tenancy' },
          { text: 'Expression language', link: '/concepts/expressions' },
          { text: 'Job queue', link: '/concepts/job-queue' },
          { text: 'Web application', link: '/concepts/web-app' },
        ],
      }],
      '/architecture/': [{
        text: 'Architecture',
        items: [
          { text: 'Overview', link: '/architecture/' },
          { text: 'Quality gates and the judge', link: '/architecture/quality-gates' },
          { text: 'Data layer', link: '/architecture/data-layer' },
          { text: 'Multi-tenancy', link: '/architecture/tenancy' },
          { text: 'Expression language', link: '/architecture/expressions' },
          { text: 'Job queue', link: '/architecture/job-queue' },
          { text: 'Web application', link: '/architecture/web-app' },
        ],
      }],
      '/internals/': [{
        text: 'Internals',
        items: [
          { text: 'Overview', link: '/internals/' },
          { text: 'Quality gates and the judge', link: '/internals/quality-gates' },
          { text: 'Data layer', link: '/internals/data-layer' },
          { text: 'Multi-tenancy', link: '/internals/tenancy' },
          { text: 'Expression language', link: '/internals/expressions' },
          { text: 'Job queue', link: '/internals/job-queue' },
          { text: 'Web application', link: '/internals/web-app' },
        ],
      }],
      '/reference/': [{ text: 'Reference', items: referenceItems }],
      '/gates': [{ text: 'Reference', items: referenceItems }],
      '/data': [{ text: 'Reference', items: referenceItems }],
      '/tenancy': [{ text: 'Reference', items: referenceItems }],
      '/development/': [{
        text: 'Development',
        items: [
          { text: 'Build and check', link: '/development/' },
          { text: 'Add a migration, a query or a rule', link: '/development/adding-things' },
          { text: 'The review standard', link: '/development/review-standard' },
          { text: 'Commit conventions', link: '/development/commits' },
          { text: 'This documentation site', link: '/development/this-site' },
        ],
      }],
      '/contributing/': [{
        text: 'Contributing',
        items: [
          { text: 'How to contribute', link: '/contributing/' },
          { text: 'License and the contributor agreement', link: '/contributing/licensing' },
          { text: 'Security policy', link: '/contributing/security' },
        ],
      }],
      '/glossary': [{ text: 'Glossary', items: [{ text: 'Glossary', link: '/glossary' }, { text: 'Vocabulary', link: '/reference/vocabulary' }] }],
    },
    footer: { message: 'Released under AGPL-3.0-only.' },
  },
})
