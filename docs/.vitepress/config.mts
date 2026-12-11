import { defineConfig } from 'vitepress'
import GithubSlugger from 'github-slugger'

// Heading anchors in the common Markdown style, so a link like page.md#some-heading works
// both on the repository host and on the site.
const slugger = new GithubSlugger()
const slugify = (s: string) => {
  slugger.reset()
  return slugger.slug(s)
}

// The path the site is served under: /launchway/.
const base = process.env.DOCS_BASE || '/launchway/'

export default defineConfig({
  title: 'Launchway',
  description: 'Launchway is a platform for Git hosting, pipelines, shared libraries, modules and artifact storage. This is an early rebuild: nothing here is usable yet.',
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
    nav: [
      { text: 'Status', link: '/status' },
      { text: 'Principles', link: '/principles' },
      { text: 'Architecture', link: '/architecture' },
      { text: 'Roadmap', link: '/roadmap/' },
      { text: 'Development', link: '/development' },
    ],
    sidebar: [
      {
        text: 'About',
        items: [
          { text: 'Home', link: '/' },
          { text: 'Status', link: '/status' },
          { text: 'Principles', link: '/principles' },
          { text: 'Architecture', link: '/architecture' },
        ],
      },
      {
        text: 'Roadmap',
        items: [
          { text: 'Overview', link: '/roadmap/' },
          { text: '1. Kernel', link: '/roadmap/stage-1-kernel' },
          { text: '2. Git hosting and pull requests', link: '/roadmap/stage-2-git-hosting' },
          { text: '3. Pipelines', link: '/roadmap/stage-3-pipelines' },
          { text: '4. Shared libraries and templates', link: '/roadmap/stage-4-libraries' },
          { text: '5. Modules and extensions', link: '/roadmap/stage-5-modules' },
          { text: '6. Storage, delivery and the rest', link: '/roadmap/stage-6-storage-and-delivery' },
        ],
      },
      {
        text: 'Working on it',
        items: [
          { text: 'Development', link: '/development' },
          { text: 'The gates', link: '/gates' },
          { text: 'The data layer', link: '/data' },
          { text: 'Contributing', link: '/contributing' },
          { text: 'Security policy', link: '/security' },
        ],
      },
    ],
    footer: {
      message: 'Released under the GNU Affero General Public License, version 3.',
    },
  },
})
