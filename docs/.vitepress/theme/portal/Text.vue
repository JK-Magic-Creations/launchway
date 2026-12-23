<script setup lang="ts">
// A sentence of the features file, with what stands between backticks shown as code.
defineProps<{ text: string }>()
</script>

<template>
  <template v-for="(piece, i) in text.split('`')" :key="i">
    <code v-if="i % 2">{{ piece }}</code>
    <template v-else>{{ piece }}</template>
  </template>
</template>
