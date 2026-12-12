<script setup lang="ts">
import DefaultTheme from 'vitepress/theme'
import Status from './components/Status.vue'
</script>

<template>
  <DefaultTheme.Layout>
    <template #doc-before><Status /></template>
  </DefaultTheme.Layout>
</template>
