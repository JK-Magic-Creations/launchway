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
  { text: 'The gates and the judge', link: '/gates' },
  { text: 'Data conventions', link: '/data' },
  { text: 'The tenancy API', link: '/reference/tenancy' },
  { text: 'The expression language', link: '/reference/expressions' },
  { text: 'The jobs API', link: '/reference/jobs' },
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
  description: 'Launchway is an early rebuild of a build and delivery platform. The foundation exists and nothing is usable yet.',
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
      { text: 'Learn', link: '/learn/' },
      { text: 'Status', link: '/start/status' },
      { text: 'Reference', link: '/reference/' },
      { text: 'Development', link: '/development/' },
      { text: 'Roadmap', link: '/roadmap' },
      { text: 'Glossary', link: '/glossary' },
      { text: 'Contributing', link: '/contributing/' },
      { text: 'Security', link: '/contributing/security' },
    ],
    socialLinks: [{ icon: 'github', link: 'https://github.com/JK-Magic-Creations/launchway' }],
    sidebar: {
      '/start/': [{ text: 'About', items: [{ text: 'Status', link: '/start/status' }, { text: 'Principles', link: '/start/principles' }, { text: 'Roadmap', link: '/roadmap' }] }],
      '/learn/': [{
        text: 'Learn, in reading order',
        items: [
          { text: 'Start here', link: '/learn/' },
          { text: '1. What Launchway is', link: '/learn/what-launchway-is' },
          { text: '2. The big picture', link: '/learn/big-picture' },
          { text: '3. Gates and the judge', link: '/learn/gates-and-the-judge' },
          { text: '4. The data layer', link: '/learn/the-data-layer' },
          { text: '5. Organizations and the wall', link: '/learn/organizations-and-the-wall' },
          { text: '6. The expression language', link: '/learn/the-expression-language' },
          { text: '7. The job queue', link: '/learn/the-job-queue' },
          { text: '8. The code-hosting screens', link: '/learn/code-hosting-screens' },
          { text: '9. How we build', link: '/learn/how-we-build' },
        ],
      }],
      '/reference/': [{ text: 'Reference', items: referenceItems }],
      '/gates': [{ text: 'Reference', items: referenceItems }],
      '/data': [{ text: 'Reference', items: referenceItems }],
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
