<script setup lang="ts">
// The badge at the top of every page that describes a part of the product.
//   built     on the main branch of the repository
//   review    written, on a branch, being reviewed
//   building  being written now
//   next      the next part to be built; nothing is written yet
import { withBase } from 'vitepress'
const props = defineProps<{ s: 'built' | 'review' | 'building' | 'next' }>()
const words = {
  built: { label: 'Built', note: 'This exists on the main branch and is covered by the checks.', chip: 'merged' },
  review: { label: 'In review', note: 'This is written and on a branch. It is not on the main branch yet.', chip: 'review' },
  building: { label: 'Being built', note: 'This is being written now, on a branch. Parts of it will change.', chip: 'building' },
  next: { label: 'Next', note: 'This is the next part to be built. Nothing is written yet.', chip: 'planned' },
}
</script>

<template>
  <p class="status-line" :class="props.s">
    <span class="chip" :class="words[props.s].chip">{{ words[props.s].label }}</span>
    <span class="status-note">{{ words[props.s].note }} <a :href="withBase('/start/status.html')">See the status page.</a></span>
  </p>
</template>

<style scoped>
.status-line { margin: 0 0 20px; display: flex; gap: 10px; align-items: baseline; flex-wrap: wrap; font-size: 14px; color: var(--vp-c-text-2); }
</style>
