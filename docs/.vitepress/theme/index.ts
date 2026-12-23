import DefaultTheme from 'vitepress/theme'
import type { Theme } from 'vitepress'
import Features from './portal/Features.vue'
import Home from './portal/Home.vue'
import Layout from './Layout.vue'
import './custom.css'
import './portal/portal.css'

export default {
  extends: DefaultTheme,
  Layout,
  enhanceApp({ app }) {
    app.component('PortalHome', Home)
    app.component('PortalFeatures', Features)
  },
} satisfies Theme
