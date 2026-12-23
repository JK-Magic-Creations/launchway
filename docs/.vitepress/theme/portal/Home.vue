<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useData, withBase } from 'vitepress'
// The files shown are the ones the pipeline checker is tested with (modules/pipelines/definition).
import approval from '../../../portal/examples/approval.yaml?raw'
import withTest from '../../../portal/examples/build-test.yaml?raw'
import plain from '../../../portal/examples/build.yaml?raw'
import refusal from '../../../portal/examples/refusal.txt?raw'
import { data as groups } from './features.data'
import Frame from './Frame.vue'
import { words } from './state'

const app: string = useData().theme.value.app
const all = groups.flatMap((g) => g.features)
const count = (s: string) => all.filter((f) => f.state === s).length
const approvals = all.find((f) => f.id === 'approvals')!

const test = ref(false)
const broken = ref(false)
const asks = ref(false)

const lines = (text: string) => text.trimEnd().split('\n')
const file = computed(() => {
  const base = new Set(lines(plain))
  const body = lines(test.value ? withTest : plain).map((line) => ({ line, kind: base.has(line) ? '' : 'new' }))
  return asks.value ? [...body, ...lines(approval).map((line) => ({ line, kind: 'plan' }))] : body
})

type Mark = 'on' | 'now' | 'bad' | 'hold' | 'skipped' | ''
interface Stop {
  name: string
  command: string
  end: string
  mark: Mark
}
const marks: Record<Mark, string> = { on: '✓', bad: '✕', hold: 'Ⅱ', skipped: '', now: '', '': '' }
const plan = computed<Stop[]>(() => {
  const bad = test.value && broken.value
  const stops: Stop[] = [{ name: 'You push', command: 'git push origin main', end: 'The file is read at this commit', mark: 'on' }]
  if (test.value) stops.push({ name: 'test', command: 'python -m unittest', end: bad ? 'Failed: 1 test did not pass' : 'Passed', mark: bad ? 'bad' : 'on' })
  stops.push({ name: 'build', command: 'python -m zipapp shop -o shop.pyz', end: bad ? 'Skipped, because test failed' : 'Passed, shop.pyz is kept', mark: bad ? 'skipped' : 'on' })
  if (asks.value) stops.push({ name: 'approve', command: 'a person decides', end: bad ? 'Skipped' : 'Waiting for a person', mark: bad ? 'skipped' : 'hold' })
  return stops
})

// The run as it is drawn: it starts as the finished run, and is played again when the file changes.
const stops = ref<Stop[]>(plan.value)
const way = ref(100)
const done = ref(true)
let clocks: number[] = []
const stopClocks = () => clocks.forEach(clearTimeout)
const at = (i: number, n: number) => (i >= n ? 100 : ((i + 0.5) / n) * 100 - (50 / n - Math.min(50 / n, 4)))
function finish() {
  const final = plan.value
  stops.value = final
  const last = final.map((s) => s.mark).lastIndexOf('skipped') >= 0 ? final.findIndex((s) => s.mark === 'bad') : final.length - 1
  way.value = final.every((s) => s.mark === 'on') ? 100 : at(last, final.length)
  done.value = true
}
function play() {
  stopClocks()
  if (matchMedia('(prefers-reduced-motion:reduce)').matches) return finish()
  const final = plan.value
  stops.value = final.map((s) => ({ ...s, end: '', mark: '' }))
  way.value = 0
  done.value = false
  let ms = 150
  final.forEach((stop, i) => {
    const later = (after: number, mark: Mark, end: string) =>
      clocks.push(window.setTimeout(() => {
        if (mark !== 'skipped') way.value = at(i, final.length)
        stops.value[i] = { ...stop, mark, end }
      }, after))
    if (stop.mark === 'skipped') {
      later(ms, stop.mark, stop.end)
      ms += 250
      return
    }
    later(ms, stop.mark === 'hold' ? 'hold' : 'now', i && stop.mark !== 'hold' ? 'Running' : stop.end)
    ms += i ? 1100 : 600
    later(ms, stop.mark, stop.end)
    ms += 150
  })
  clocks.push(window.setTimeout(finish, ms))
}
const say = computed(() => {
  if (!done.value) return asks.value ? 'Preview of a run that waits for approval' : 'Running the file above'
  if (test.value && broken.value) return 'The test failed, so nothing after it ran.'
  return asks.value ? 'Preview: this run would wait here for a person.' : 'Finished. Every step passed.'
})
watch(test, (on) => on || (broken.value = false))
watch([test, broken, asks], play)
onMounted(play)
onBeforeUnmount(stopClocks)
</script>

<template>
  <Frame>
    <div class="wrap">
      <div class="hero">
        <div>
          <h1>Push your code. Your own machines do the rest.</h1>
          <p class="lead">Launchway keeps your Git repositories, runs your pipeline on every push and writes down who did what. You host it yourself, and every feature is free.</p>
          <div class="act"><a class="b p" :href="withBase('/guide/')">Get started</a><a class="b" :href="withBase('/features.html')">See the features</a></div>
        </div>
        <div class="sheet">
          <div class="try">
            <fieldset>
              <legend>Change the file and see the run it makes</legend>
              <label class="sw"><input v-model="test" type="checkbox"><span>Add a test</span></label>
              <label class="sw"><input v-model="broken" type="checkbox" :disabled="!test"><span>Make the test fail</span></label>
              <label class="sw"><input v-model="asks" type="checkbox"><span>Add a wait for approval <span class="st" :class="approvals.state">{{ words[approvals.state] }}</span></span></label>
            </fieldset>
          </div>
          <header><span>The pipeline file</span><code>.launchway/pipeline.yaml</code></header>
          <pre tabindex="0" aria-label="The pipeline file"><span v-for="(l, i) in file" :key="i" :class="l.kind">{{ l.line }}</span></pre>
        </div>
      </div>
      <section class="run" aria-label="The run this file makes">
        <div class="say"><p role="status">{{ say }}</p><button class="b" type="button" @click="play">Push again</button></div>
        <div class="lane">
          <div class="strip" aria-hidden="true" :style="{ '--p': way + '%' }"><i class="done" /></div>
          <ol class="stops">
            <li v-for="s in stops" :key="s.name" :class="s.mark"><i aria-hidden="true">{{ marks[s.mark] }}</i><b>{{ s.name }}</b><code>{{ s.command }}</code><small>{{ s.end }}</small></li>
          </ol>
        </div>
        <div v-if="asks && approvals.state !== 'works'" class="ask">
          <h3>Not built yet</h3>
          <p>If you push this file today, Launchway refuses it and says why:</p>
          <p><code>{{ refusal.trim() }}</code></p>
        </div>
      </section>
    </div>
    <section class="band">
      <div class="wrap">
        <h2>What you get</h2>
        <div class="two">
          <div><h3>A pipeline is a file next to your code</h3><p>Name the steps, the container image and the commands. The same file at the same commit always means the same steps.</p></div>
          <div><h3>Work runs where you choose</h3><p>A Station is the small program that runs your steps on your laptop, a server or Kubernetes. It calls out to Launchway, so you open no door into your network.</p></div>
          <div><h3>Secrets stay with you</h3><p>The file says where a secret is, never what it is. Your Station looks it up at the moment of use and hides it in the output.</p></div>
          <div><h3>People, scripts and assistants share one set of rules</h3><p>The command line and the tools for an AI assistant are both made from the API, and all three check the same permissions.</p></div>
        </div>
      </div>
    </section>
    <section class="ways">
      <div class="wrap">
        <h2>Where to go next</h2>
        <a :href="withBase('/features.html')"><b>Features</b><span>{{ count('works') }} things that work today, {{ count('building') }} being built and {{ count('planned') }} planned, each marked as what it is.</span></a>
        <a :href="withBase('/overview/')"><b>Learn</b><span>Short lessons with diagrams, from the first idea to the details.</span></a>
        <a :href="withBase('/guide/')"><b>Get started</b><span>What you need and how to install it.</span></a>
        <a :href="withBase('/reference/')"><b>Reference</b><span>Every key of the pipeline file, the commands, the API and the tools for assistants.</span></a>
      </div>
    </section>
    <section v-if="app" class="end">
      <div class="wrap">
        <h2>Bring a repository and try it.</h2>
        <p>Launchway is young and changes every day. Tell us what you would build with it.</p>
        <a class="b p" :href="`${app}/register`">Ask for access</a>
      </div>
    </section>
  </Frame>
</template>
