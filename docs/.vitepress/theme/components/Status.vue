<script setup lang="ts">
// The status of a page, read from its front matter (`status: exists | in-development | next`). Layout.vue places it
// above the page, so a page never types its own status.
//   exists          on the main branch and covered by the checks
//   in-development  on a branch (named by `branch` in the front matter) or being written; details can change
//   next            not built; the page states what is fixed
import { useData, withBase } from 'vitepress'
const { frontmatter } = useData()
const words: Record<string, { label: string; note: string; chip: string }> = {
  exists: { label: 'Built', note: 'On the main branch and covered by the checks.', chip: 'merged' },
  'in-development': { label: 'Building', note: 'Partly built or being written. Details can change.', chip: 'building' },
  next: { label: 'Planned', note: 'Not built yet. The page states the design the code will be written against.', chip: 'planned' },
}
</script>

<template>
  <p v-if="words[frontmatter.status]" class="status-line" :class="frontmatter.status">
    <span class="chip" :class="words[frontmatter.status].chip">{{ words[frontmatter.status].label }}</span>
    <span class="status-note">{{ words[frontmatter.status].note }}<template v-if="frontmatter.status === 'in-development' && frontmatter.branch"> The code this page describes is on the branch <code>{{ frontmatter.branch }}</code> and is not merged.</template> <a :href="withBase('/roadmap.html')">Roadmap</a></span>
  </p>
</template>

<style scoped>
.status-line { margin: 0 0 20px; display: flex; gap: 10px; align-items: baseline; flex-wrap: wrap; font-size: 14px; color: var(--vp-c-text-2); }
</style>
