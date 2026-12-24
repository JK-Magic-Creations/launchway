import { defineConfig } from 'vitepress'
import GithubSlugger from 'github-slugger'
import { createHash } from 'node:crypto'
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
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
// Where the application a visitor signs in to is served. Empty, the default: the site has no way in.
const app = (process.env.DOCS_APP_URL || '').replace(/\/$/, '')

const referenceItems = [
  { text: "Reference", link: '/reference/' },
  { text: "Run the server", link: '/reference/run-the-server' },
  { text: "Configuration", link: '/reference/configuration' },
  { text: "Limits", link: '/reference/limits' },
  { text: "Errors", link: '/reference/errors' },
  { text: "Schema", link: '/reference/schema' },
  { text: "Tenancy API", link: '/reference/tenancy-api' },
  { text: "Jobs API", link: '/reference/jobs-api' },
  { text: "Data inventory", link: '/reference/data-inventory' },
  { text: "Ledger API", link: '/reference/ledger-api' },
  { text: "Audit trail operations", link: '/reference/audit-trail' },
  { text: "Module API", link: '/reference/module-api' },
  { text: "Blob storage reference", link: '/reference/blob' },
  { text: "Projects reference", link: '/reference/projects' },
  { text: "Role server operations", link: '/reference/role-servers' },
  { text: "API contract", link: '/reference/api-contract' },
  { text: "Command-line reference", link: '/reference/cli' },
  { text: "Using the API explorer", link: '/reference/api-explorer' },
  { text: "Tools endpoint (MCP)", link: '/reference/mcp' },
  { text: "Operator access reference", link: '/reference/operator-access' },
  { text: "People and Organizations reference", link: '/reference/people-and-organizations' },
  { text: "Expressions reference", link: '/reference/expressions' },
  { text: "Pipeline file reference", link: '/reference/pipeline-file' },
  { text: "Feature ledger", collapsed: true, items: [
    { text: "Feature ledger: all areas", link: '/reference/feature-ledger' },
    { text: "Pipeline definition", link: '/reference/features/pipeline-definition' },
    { text: "Pipelines", link: '/reference/features/pipelines' },
    { text: "Pipeline execution", link: '/reference/features/pipeline-execution' },
    { text: "Kernel parts", link: '/reference/features/kernel-parts' },
    { text: "Delivery", link: '/reference/features/delivery' },
    { text: "Git hosting", link: '/reference/features/git-hosting' },
    { text: "Git access and integration", link: '/reference/features/git-access-and-integration' },
    { text: "Device management", link: '/reference/features/devices' },
    { text: "Pull requests and review", link: '/reference/features/pull-requests' },
    { text: "Shared pipeline library", link: '/reference/features/shared-library' },
    { text: "Git: SSH, mirrors, import and large files", link: '/reference/features/git-ssh-mirrors-and-large-files' },
    { text: "Triggers and schedules", link: '/reference/features/triggers-and-schedules' },
    { text: "Fan-out, services and caches", link: '/reference/features/fan-out-services-and-caches' },
    { text: "Image build, scanning and signing", link: '/reference/features/build-scan-and-sign' },
    { text: "Vault and secret connectors", link: '/reference/features/vault' },
    { text: "Registry, Helm and packages", link: '/reference/features/registry-and-packages' },
    { text: "Command line, MCP server and skills", link: '/reference/features/command-line-mcp-and-skills' },
    { text: "Graph reads, events and notifications", link: '/reference/features/records-events-and-notifications' },
    { text: "Install, operations and migration", link: '/reference/features/operations-and-migration' },
    { text: "Work tracking and dashboards", link: '/reference/features/work-tracking-and-dashboards' },
  ] },
  { text: "Glossary", link: '/glossary' },
  { text: "Decisions", link: '/open-decisions' },
]

const developingItems = [
  { text: "Contributing: start here", link: '/development/' },
  { text: "Build and check", link: '/development/build-and-check' },
  { text: "Make targets", link: '/development/make-targets' },
  { text: "Repository layout", link: '/development/repository-layout' },
  { text: "CI runner requirements", link: '/development/ci-runner-requirements' },
  { text: "Gates and the judge", collapsed: false, items: [
    { text: "Gates", link: '/development/gates/' },
    { text: "The judge", link: '/development/gates/judge' },
    { text: "Judge threat model", link: '/development/gates/judge-threat-model' },
    { text: "Judge stages", link: '/development/gates/judge-stages' },
    { text: "Web gates", link: '/development/gates/web-gates' },
    { text: "Architecture tests", link: '/development/gates/archtest' },
    { text: "Layers and import rules", link: '/development/layers' },
    { text: "Rules", link: '/development/rules' },
    { text: "Migration check", link: '/development/migration-check' },
    { text: "Gates reference", link: '/gates' },
  ] },
  { text: "Changing the code", collapsed: false, items: [
    { text: "Add a walled table", link: '/development/add-a-walled-table' },
    { text: "Add a migration", link: '/development/add-a-migration' },
    { text: "Add a query", link: '/development/add-a-query' },
    { text: "Add a job kind", link: '/development/add-a-job-kind' },
    { text: "Write a module", link: '/development/write-a-module' },
    { text: "Add an API operation", link: '/development/add-an-api-operation' },
    { text: "Add a web page", link: '/development/add-a-web-page' },
    { text: "First run of an installation", link: '/development/first-run' },
    { text: "The operator's first run and account", link: '/development/operator-account' },
    { text: "Create an Organization", link: '/development/create-an-organization' },
    { text: "First run of an Owner", link: '/development/owner-first-run' },
    { text: "Add a rule or a gate", link: '/development/add-a-rule-or-gate' },
    { text: "The review standard", link: '/development/review-standard' },
    { text: "Commit conventions", link: '/development/commits' },
    { text: "This documentation site", link: '/development/this-site' },
  ] },
  { text: "How to contribute", collapsed: false, items: [
    { text: "How to contribute", link: '/contributing/' },
    { text: "License and the contributor agreement", link: '/contributing/licensing' },
    { text: "Writing documentation pages", link: '/contributing/writing-pages' },
    { text: "Security policy", link: '/contributing/security' },
  ] },
]

const overviewItems = [{
  text: 'Overview',
  items: [
    { text: "Overview", link: '/overview/' },
    { text: "Features", link: '/features' },
    { text: "Product model", link: '/concepts/product-model' },
    { text: "Design principles", link: '/concepts/principles' },
    { text: "Security model", link: '/concepts/security-model' },
    { text: "Scale model", link: '/concepts/scale-model' },
    { text: "Your pipeline is yours", link: '/concepts/your-pipeline-is-yours' },
    { text: "Roadmap", link: '/roadmap' },
    { text: "Decisions", link: '/open-decisions' },
    { text: "Glossary", link: '/glossary' },
    { text: "How to read these docs", link: '/how-to-read' },
  ],
}]

const guideItems = [{
  text: 'Guides',
  items: [
    { text: "Guides", link: '/guide/' },
    { text: "Run the server", link: '/reference/run-the-server' },
    { text: "Back up and restore", link: '/guide/backup-and-restore' },
    { text: "Open an installation through Cloudflare", link: '/guide/cloudflare' },
    { text: "Using the command line", link: '/guide/command-line' },
    { text: "Install on Kubernetes", link: '/guide/install-on-kubernetes' },
    { text: "Using pipelines", link: '/guide/pipelines' },
    { text: "Variables", link: '/guide/variables' },
    { text: "Using the shared library", link: '/guide/library' },
    { text: "Using Git hosting", link: '/guide/git-hosting' },
    { text: "Using the registry", link: '/guide/registry' },
    { text: "Run a Station", link: '/guide/run-a-station' },
    { text: "Invite and remove members", link: '/guide/manage-members' },
    { text: "Connect an identity provider", link: '/guide/connect-an-identity-provider' },
    { text: "Roll out an image to a fleet", link: '/guide/fleet-rollout' },
    { text: "Set up devices for a small office", link: '/guide/small-office-devices' },
  ],
}]

// The top of the sidebar of every design section: the three depths of the same parts.
const designItems = {
  text: 'Design',
  items: [
    { text: "Design: start here", link: '/design/' },
    { text: "Concepts", link: '/concepts/' },
    { text: "Architecture", link: '/architecture/' },
    { text: "Internals", link: '/internals/' },
  ],
}

// A diagram is drawn once in light and once in dark by tools/render-diagrams.mjs, named by a hash of its source, and
// the page shows the drawing that fits the reader's theme. Nothing is drawn in the browser. A diagram without a drawing
// stops the build.
const diagramKey = (src: string) => createHash('sha256').update(src.trim()).digest('hex').slice(0, 16)
const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;')

export default defineConfig({
  title: 'Launchway',
  description: 'Launchway: Git hosting, pipelines and delivery in one platform, with every Organization walled off and every action on the record. Self-hosted or hosted, every feature free.',
  lang: 'en-US',
  base,
  cleanUrls: false,
  lastUpdated: false,
  srcExclude: ['**/node_modules/**', 'README.md'],
  // A page that moved keeps its old address: redirects.json names the successor, and a small page is written for each.
  buildEnd(siteConfig) {
    const { redirects } = JSON.parse(readFileSync(join(docsDir, 'redirects.json'), 'utf8')) as { redirects: Record<string, string> }
    const url = (md: string) => base + md.replace(/\.md$/, '.html')
    for (const [from, to] of Object.entries(redirects)) {
      const file = join(siteConfig.outDir, from.replace(/\.md$/, '.html'))
      mkdirSync(dirname(file), { recursive: true })
      writeFileSync(file, `<!DOCTYPE html>\n<html lang="en-US">\n<head>\n<meta charset="utf-8">\n<title>This page moved</title>\n<meta name="robots" content="noindex">\n<meta http-equiv="refresh" content="0; url=${url(to)}">\n<link rel="canonical" href="${url(to)}">\n</head>\n<body>\n<p>This page moved to <a href="${url(to)}">${url(to)}</a>.</p>\n</body>\n</html>\n`)
    }
  },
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
    app,
    logo: '/logo.svg',
    siteTitle: 'Launchway',
    search: { provider: 'local' },
    outline: { level: [2, 3] },
    nav: [
      { text: 'Overview', link: '/overview/', activeMatch: '^/(overview/|roadmap)' },
      { text: 'Guides', link: '/guide/', activeMatch: '^/guide/' },
      { text: 'Design', activeMatch: '^/(design|concepts|architecture|internals)/', items: [
        { text: 'Start here', link: '/design/' },
        { text: 'Concepts', link: '/concepts/' },
        { text: 'Architecture', link: '/architecture/' },
        { text: 'Internals', link: '/internals/' },
      ] },
      { text: 'Reference', link: '/reference/', activeMatch: '^/(reference/|glossary|open-decisions)' },
      { text: 'Contributing', link: '/development/', activeMatch: '^/(development|contributing)/|^/gates' },
    ],
    socialLinks: [{ icon: 'github', link: 'https://github.com/JK-Magic-Creations/launchway' }],
    sidebar: {
      '/design/': [designItems],
      '/concepts/': [designItems, {
        text: 'Concepts',
        items: [
          { text: "Concepts", link: '/concepts/' },
          { text: "Product model", link: '/concepts/product-model' },
          { text: "Design invariants", link: '/concepts/principles' },
          { text: "Security model", link: '/concepts/security-model' },
          { text: "Scale model", link: '/concepts/scale-model' },
          { text: "Data layer", link: '/concepts/data-layer' },
          { text: "Multi-tenancy", link: '/concepts/tenancy' },
          { text: "Expression language", link: '/concepts/expressions' },
          { text: "Job queue", link: '/concepts/job-queue' },
          { text: "Encryption at rest", link: '/concepts/encryption-at-rest' },
          { text: "Data classification", link: '/concepts/data-classification' },
          { text: "API framework", link: '/concepts/api' },
          { text: "Entry ledger", link: '/concepts/ledger' },
          { text: "Audit trail", link: '/concepts/audit-trail' },
          { text: "Trail pages", link: '/concepts/trail-pages' },
          { text: "Modules", link: '/concepts/modules' },
          { text: "Blob storage", link: '/concepts/blob' },
          { text: "Projects", link: '/concepts/projects' },
          { text: "Web application", link: '/concepts/web-app' },
          { text: "API explorer", link: '/concepts/api-explorer' },
          { text: "Operator access", link: '/concepts/operator-access' },
          { text: "Organizations and their people", link: '/concepts/organization-people' },
          { text: "Your pipeline is yours", link: '/concepts/your-pipeline-is-yours' },
          { text: "Protected pipeline definitions", link: '/concepts/protected-pipeline-definitions' },
          { text: "Next", collapsed: false, items: [
            { text: "Stations", link: '/concepts/next/stations' },
            { text: "Storage placement", link: '/concepts/next/storage-placement' },
            { text: "Records", link: '/concepts/next/records' },
            { text: "Inventory", link: '/concepts/next/inventory' },
            { text: "Identity and access", link: '/concepts/next/identity-and-access' },
            { text: "Pipelines", link: '/concepts/next/pipelines' },
            { text: "Git hosting", link: '/concepts/next/git-hosting' },
            { text: "Shared library and extensions", link: '/concepts/next/library' },
            { text: "Machines and images", link: '/concepts/next/machines' },
            { text: "Device management", link: '/concepts/next/devices' },
            { text: "Vault and secrets", link: '/concepts/next/vault' },
            { text: "Registry and packages", link: '/concepts/next/registry' },
            { text: "Delivery", link: '/concepts/next/delivery' },
            { text: "Work tracking and dashboards", link: '/concepts/next/work-tracking' },
            { text: "Install and operations", link: '/concepts/next/operations' },
            { text: "Command line, MCP server and skills", link: '/concepts/next/interfaces' },
          ] },
        ],
      }],
      '/architecture/': [designItems, {
        text: 'Architecture',
        items: [
          { text: "Architecture", link: '/architecture/' },
          { text: "Security", link: '/architecture/security' },
          { text: "Scale", link: '/architecture/scale' },
          { text: "Server roles and placement", link: '/architecture/server-roles' },
          { text: "Data layer", collapsed: true, items: [
            { text: "Data layer", link: '/architecture/data/' },
            { text: "Transactions", link: '/architecture/data/transactions' },
            { text: "Migrations", link: '/architecture/data/migrations' },
          ] },
          { text: "Multi-tenancy", collapsed: true, items: [
            { text: "The wall", link: '/architecture/tenancy/wall' },
            { text: "Organization lifecycle", link: '/architecture/tenancy/lifecycle' },
          ] },
          { text: "Expression language", collapsed: true, items: [
            { text: "Expression language", link: '/architecture/expressions' },
          ] },
          { text: "Job queue", collapsed: true, items: [
            { text: "Job queue", link: '/architecture/jobs/' },
            { text: "Leases and fencing", link: '/architecture/jobs/leases-and-fencing' },
            { text: "Fairness", link: '/architecture/jobs/fairness' },
          ] },
          { text: "Encryption at rest", collapsed: true, items: [
            { text: "Encryption at rest", link: '/architecture/crypt/' },
          ] },
          { text: "Secrets and keys", collapsed: true, items: [
            { text: "Secrets and keys", link: '/architecture/keys/' },
            { text: "Vault", link: '/architecture/vault/' },
          ] },
          { text: "Data classification", collapsed: true, items: [
            { text: "Data classification", link: '/architecture/classification/' },
          ] },
          { text: "Modules", link: '/architecture/modules/' },
          { text: "Entry ledger", collapsed: true, items: [
            { text: "Entry ledger", link: '/architecture/ledger/' },
          ] },
          { text: "Software graph", collapsed: true, items: [
            { text: "Software graph", link: '/architecture/graph/' },
          ] },
          { text: "Blob storage", collapsed: true, items: [
            { text: "Blob storage", link: '/architecture/blob/' },
            { text: "Growing objects", link: '/architecture/blob/growing' },
          ] },
          { text: "Projects", collapsed: true, items: [
            { text: "Projects", link: '/architecture/projects/' },
          ] },
          { text: "Operator access", collapsed: true, items: [
            { text: "Operator access", link: '/architecture/access/' },
            { text: "People and Organization operations", link: '/architecture/access/people' },
            { text: "Members: inviting and removing", link: '/architecture/access/members' },
            { text: "Stations: identity and claims", link: '/architecture/access/stations' },
            { text: "API tokens", link: '/architecture/access/tokens' },
            { text: "Signing in through an identity provider", link: '/architecture/access/identity-providers' },
          ] },
          { text: "API framework", collapsed: true, items: [
            { text: "API framework", link: '/architecture/api/' },
            { text: "Streams", link: '/architecture/api/streams' },
          ] },
          { text: "Web application", collapsed: true, items: [
            { text: "Web application", link: '/architecture/web/' },
            { text: "Web security", link: '/architecture/web/security' },
            { text: "Web design rules", link: '/architecture/web/design' },
          ] },
          { text: "Pipelines (next)", collapsed: true, items: [
            { text: "Pipelines", link: '/architecture/pipelines/' },
            { text: "Pipeline definition", link: '/architecture/pipelines/definition' },
            { text: "Pipeline execution", link: '/architecture/pipelines/execution' },
            { text: "Delivery", link: '/architecture/pipelines/delivery' },
          ] },
          { text: "Git hosting (next)", collapsed: true, items: [
            { text: "Git hosting", link: '/architecture/git/' },
            { text: "Git server transport", link: '/architecture/git/transport' },
            { text: "Pull requests and review", link: '/architecture/git/review' },
            { text: "Git access and integration", link: '/architecture/git/access' },
          ] },
          { text: "Container registry (next)", collapsed: true, items: [
            { text: "Container registry", link: '/architecture/registry/' },
          ] },
          { text: "Shared library (next)", collapsed: true, items: [
            { text: "Shared library", link: '/architecture/library/' },
            { text: "Extensions", link: '/architecture/library/extensions' },
          ] },
          { text: "Machines and images (next)", collapsed: true, items: [
            { text: "Machines and fleets", link: '/architecture/machines/' },
            { text: "Images", link: '/architecture/machines/images' },
            { text: "Adopt and convert machines", link: '/architecture/machines/adopt' },
          ] },
          { text: "Delivery (next)", collapsed: true, items: [
            { text: "Environments", link: '/architecture/delivery/' },
          ] },
          { text: "Feature toggles (next)", collapsed: true, items: [
            { text: "Toggle evaluation", link: '/architecture/toggles/' },
          ] },
          { text: "Device management (next)", collapsed: true, items: [
            { text: "Device management", link: '/architecture/devices/' },
            { text: "Setup profiles", link: '/architecture/devices/setup-profiles' },
          ] },
          { text: "Inventory (next)", collapsed: true, items: [
            { text: "Inventory", link: '/architecture/inventory/' },
          ] },
        ],
      }],
      '/internals/': [designItems, {
        text: 'Internals',
        items: [
          { text: "Internals", link: '/internals/' },
          { text: "Data layer", collapsed: true, items: [
            { text: "Transaction handle", link: '/internals/data/transaction-handle' },
            { text: "Migration runner", link: '/internals/data/migration-runner' },
            { text: "Setup and login check", link: '/internals/data/setup-and-login-check' },
          ] },
          { text: "Multi-tenancy", collapsed: true, items: [
            { text: "Binding", link: '/internals/tenancy/binding' },
            { text: "Sweep", link: '/internals/tenancy/sweep' },
            { text: "Wall suite", link: '/internals/tenancy/wall-suite' },
          ] },
          { text: "Job queue", collapsed: true, items: [
            { text: "Claim path", link: '/internals/jobs/claim-path' },
            { text: "Wakes and folds", link: '/internals/jobs/wakes-and-folds' },
            { text: "Servers and saturation", link: '/internals/jobs/servers-and-saturation' },
            { text: "Failure, schedules and singletons", link: '/internals/jobs/failure-schedules-singletons' },
          ] },
          { text: "Encryption at rest", collapsed: true, items: [
            { text: "Envelope and keys", link: '/internals/crypt/envelope-and-keys' },
          ] },
          { text: "Data classification", collapsed: true, items: [
            { text: "The classification checks", link: '/internals/classification/checks' },
          ] },
          { text: "Modules", collapsed: true, items: [
            { text: "The unit of work", link: '/internals/modules/unit-of-work' },
          ] },
          { text: "Entry ledger", collapsed: true, items: [
            { text: "Entries", link: '/internals/ledger/entries' },
          ] },
          { text: "Blob storage", collapsed: true, items: [
            { text: "Blob storage mechanisms", link: '/internals/blob/' },
            { text: "Growing objects: mechanisms", link: '/internals/blob/growing' },
          ] },
          { text: "Expression language", collapsed: true, items: [
            { text: "Expression check", link: '/internals/expressions/check' },
            { text: "Expression metering", link: '/internals/expressions/metering' },
          ] },
          { text: "API framework", collapsed: true, items: [
            { text: "Request pipeline", link: '/internals/api/pipeline' },
            { text: "Idempotency and audit", link: '/internals/api/idempotency-and-audit' },
            { text: "Limits and cursors", link: '/internals/api/limits-and-cursors' },
            { text: "Contract checks", link: '/internals/api/contract-checks' },
          ] },
          { text: "Web application", collapsed: true, items: [
            { text: "Web structure", link: '/internals/web/structure' },
          ] },
        ],
      }],
      '/reference/': [{ text: 'Reference', items: referenceItems }],
      '/development/': [{ text: 'Contributing', items: developingItems }],
      '/contributing/': [{ text: 'Contributing', items: developingItems }],
      '/gates': [{ text: 'Contributing', items: developingItems }],
      '/overview/': overviewItems,
      '/how-to-read': overviewItems,
      '/roadmap': overviewItems,
      '/glossary': [{ text: 'Reference', items: referenceItems }],
      '/open-decisions': [{ text: 'Reference', items: referenceItems }],
      '/guide/': guideItems,
    },
    footer: { message: 'Released under AGPL-3.0-only.' },
  },
})
