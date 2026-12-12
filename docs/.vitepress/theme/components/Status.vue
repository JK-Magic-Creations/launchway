<script setup lang="ts">
// The badge at the top of every page that describes a part of the product.
//   built    on the main branch of the repository
//   review   written, on a branch, being reviewed
//   designed designed and not built: nothing of it exists
import { withBase } from 'vitepress'
const props = defineProps<{ s: 'built' | 'review' | 'designed' }>()
const words = {
  built: { label: 'Built (on main)', note: 'This exists on the main branch and is covered by the checks.' },
  review: { label: 'In review', note: 'This is written and on a branch. It is not on the main branch yet.' },
  designed: { label: 'Designed, not built', note: 'This is a design. No code for it exists yet.' },
}
</script>

<template>
  <p class="status-line" :class="props.s">
    <span class="chip" :class="props.s === 'built' ? 'merged' : props.s === 'review' ? 'review' : 'planned'">{{ words[props.s].label }}</span>
    <span class="status-note">{{ words[props.s].note }} <a :href="withBase('/start/status.html')">See the status page.</a></span>
  </p>
</template>

<style scoped>
.status-line { margin: 0 0 20px; display: flex; gap: 10px; align-items: baseline; flex-wrap: wrap; font-size: 14px; color: var(--vp-c-text-2); }
</style>
