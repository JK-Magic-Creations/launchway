<script setup lang="ts">
import { useData, withBase } from 'vitepress'

defineProps<{ at?: string }>()
const nav = [
  ['features', 'Features', '/features.html'],
  ['learn', 'Learn', '/overview/'],
  ['start', 'Get started', '/guide/'],
  ['reference', 'Reference', '/reference/'],
]
// Where the application is, from the build (DOCS_APP_URL): with none, nothing here leads to one.
const app: string = useData().theme.value.app
const skip = () => document.getElementById('portal-main')?.focus()
</script>

<template>
  <div class="portal">
    <button class="b skip" type="button" @click="skip">Skip to the page</button>
    <div class="wrap">
      <header class="top">
        <a class="brand" :href="withBase('/')">
          <svg viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="M5 21 9.6 3.5h4.8L19 21" /><path d="M12 19v2M12 14.5v2M12 10v2" /></svg>
          <span>Launchway</span>
        </a>
        <nav aria-label="Main">
          <a v-for="[key, word, path] in nav" :key="key" :href="withBase(path)" :aria-current="at === key ? 'page' : undefined">{{ word }}</a>
        </nav>
        <div v-if="app" class="acts">
          <a class="b" :href="`${app}/organization/sign-in`">Sign in</a>
          <a class="b p" :href="`${app}/register`">Register</a>
        </div>
      </header>
    </div>
    <main id="portal-main" tabindex="-1">
      <slot />
    </main>
    <footer>
      <div class="wrap">
        <span>Launchway. Self-hosted or hosted, every feature free.</span>
        <a :href="withBase('/design/')">For contributors: design and code</a>
      </div>
    </footer>
  </div>
</template>
