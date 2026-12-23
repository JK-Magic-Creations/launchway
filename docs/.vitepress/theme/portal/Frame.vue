<script setup lang="ts">
import { withBase } from 'vitepress'

defineProps<{ at?: string }>()
const nav = [
  ['features', 'Features', '/features.html'],
  ['learn', 'Learn', '/overview/'],
  ['start', 'Get started', '/guide/'],
  ['reference', 'Reference', '/reference/'],
]
const skip = () => document.getElementById('portal-main')?.focus()
</script>

<template>
  <div class="portal">
    <button class="b skip" type="button" @click="skip">Skip to the page</button>
    <div class="wrap">
      <header class="top">
        <a class="brand" :href="withBase('/')">Launchway</a>
        <nav aria-label="Main">
          <a v-for="[key, word, path] in nav" :key="key" :href="withBase(path)" :aria-current="at === key ? 'page' : undefined">{{ word }}</a>
        </nav>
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
