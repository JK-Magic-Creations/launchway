<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { data as groups, type Feature, type State } from './features.data'
import Frame from './Frame.vue'
import Text from './Text.vue'
import { words } from './state'

const all = groups.flatMap((g) => g.features)
const query = ref('')
const show = ref<State | 'all'>('all')
const choices = [
  { value: 'all' as const, word: 'Everything', n: all.length },
  ...(Object.keys(words) as State[]).map((s) => ({ value: s, word: words[s], n: all.filter((f) => f.state === s).length })),
]
const matches = (group: string, f: Feature) =>
  (show.value === 'all' || show.value === f.state) &&
  query.value
    .trim()
    .toLowerCase()
    .split(/\s+/)
    .every((w) => [f.name, f.line, f.detail, f.example ?? '', group].join(' ').toLowerCase().includes(w))
const shown = computed(() =>
  groups.map((g) => ({ name: g.name, features: g.features.filter((f) => matches(g.name, f)) })).filter((g) => g.features.length),
)
const count = computed(() => shown.value.reduce((n, g) => n + g.features.length, 0))
const clear = () => {
  query.value = ''
  show.value = 'all'
  document.getElementById('fq')?.focus()
}

// An address names one feature, which is opened, or a state, which is chosen.
const open = ref('')
onMounted(async () => {
  const name = location.hash.slice(1)
  if (name in words) show.value = name as State
  else if (all.some((f) => f.id === name)) {
    open.value = name
    await nextTick()
    document.getElementById(name)?.scrollIntoView()
  }
})
</script>

<template>
  <Frame at="features">
    <div class="wrap page">
      <h1>Features</h1>
      <p class="lead">Grouped by what you want to do. Each one says whether it works today, is being built or is planned. All of them are free.</p>
      <div class="tools">
        <label class="q">Search the features<input id="fq" v-model="query" class="in" type="search" autocomplete="off" placeholder="For example: secrets, SSH, approval"></label>
        <fieldset class="pick">
          <legend>Show</legend>
          <label v-for="c in choices" :key="c.value"><input v-model="show" type="radio" name="show" :value="c.value"><span>{{ c.word }} ({{ c.n }})</span></label>
        </fieldset>
      </div>
      <p class="count" role="status">{{ count === all.length ? `${count} features` : `${count} of ${all.length} features` }}</p>
      <section v-for="g in shown" :key="g.name" class="grp">
        <h2>{{ g.name }}</h2>
        <div class="ft">
          <details v-for="f in g.features" :id="f.id" :key="f.id" :open="open === f.id">
            <summary><b>{{ f.name }}</b><span class="st" :class="f.state">{{ words[f.state] }}</span><small><Text :text="f.line" /></small></summary>
            <div class="in2">
              <p><Text :text="f.detail" /></p>
              <div v-if="f.example" class="code"><pre tabindex="0"><code>{{ f.example }}</code></pre></div>
              <p v-if="f.limit"><b>Not yet:</b> <Text :text="f.limit" /></p>
              <p class="src">State taken from {{ f.source }}</p>
            </div>
          </details>
        </div>
      </section>
      <div v-if="!count" class="none">
        <h2>Nothing matches</h2>
        <p>Try a shorter word, or look at everything.</p>
        <button class="b" type="button" @click="clear">Clear the search and filter</button>
      </div>
    </div>
  </Frame>
</template>
