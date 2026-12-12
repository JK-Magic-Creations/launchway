<script setup lang="ts">
// The badge at the top of every page that describes a part of the product.
//   built     on the main branch of the repository
//   review    written, on a branch, being reviewed
//   building  being written now
//   next      the next part to be built; nothing is written yet
import { withBase } from 'vitepress'
const props = defineProps<{ s: 'built' | 'review' | 'building' | 'next' }>()
const words = {
  built: { label: 'Available', note: 'On the main branch and covered by the checks.', chip: 'merged' },
  review: { label: 'In review', note: 'Written and on a branch; not yet on the main branch.', chip: 'review' },
  building: { label: 'In development', note: 'Being written now. Details will change.', chip: 'building' },
  next: { label: 'Next', note: 'The next area to be built. Nothing is written yet.', chip: 'planned' },
}
</script>

<template>
  <p class="status-line" :class="props.s">
    <span class="chip" :class="words[props.s].chip">{{ words[props.s].label }}</span>
    <span class="status-note">{{ words[props.s].note }} <a :href="withBase('/roadmap.html')">Roadmap</a></span>
  </p>
</template>

<style scoped>
.status-line { margin: 0 0 20px; display: flex; gap: 10px; align-items: baseline; flex-wrap: wrap; font-size: 14px; color: var(--vp-c-text-2); }
</style>
