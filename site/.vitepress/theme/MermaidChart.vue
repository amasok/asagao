<script setup>
// 図 (Mermaid) を、そのページを開いたときだけ読み込んで描く。描けないときは、元の文字のまま出す。
import { nextTick, onMounted, ref, watch } from 'vue'
import { useData } from 'vitepress'

const { isDark } = useData()
const source = ref()
const svg = ref('')
const width = ref(0)
let text = ''

const colors = {
  light: { fill: '#f1effc', line: '#7a72b8', ink: '#26243f', edge: '#ffffff', note: '#f7f6fd' },
  dark: { fill: '#2a2850', line: '#8d86d6', ink: '#e8e6f7', edge: '#17162b', note: '#201f3d' },
}

async function draw() {
  const { default: mermaid } = await import('mermaid')
  const c = isDark.value ? colors.dark : colors.light
  mermaid.initialize({
    startOnLoad: false,
    securityLevel: 'strict',
    theme: 'base',
    look: 'classic',
    flowchart: { wrappingWidth: 340, padding: 12 },
    fontFamily: getComputedStyle(document.body).fontFamily,
    themeVariables: {
      darkMode: isDark.value,
      background: c.edge,
      primaryColor: c.fill,
      primaryTextColor: c.ink,
      primaryBorderColor: c.line,
      lineColor: c.line,
      textColor: c.ink,
      secondaryColor: c.note,
      tertiaryColor: c.note,
      tertiaryBorderColor: c.line,
      clusterBkg: c.note,
      clusterBorder: c.line,
      edgeLabelBackground: c.edge,
      noteBkgColor: c.note,
      noteTextColor: c.ink,
      noteBorderColor: c.line,
      fontSize: '15px',
    },
  })
  try {
    const made = await mermaid.render(`chart-${Math.random().toString(36).slice(2)}`, text)
    width.value = Math.ceil(Number(/viewBox="[-\d.]+ [-\d.]+ ([\d.]+)/.exec(made.svg)?.[1] ?? 0))
    svg.value = made.svg
  } catch (e) {
    console.error(e)
  }
}

onMounted(async () => {
  text = source.value.textContent
  await nextTick()
  await draw()
  watch(isDark, draw)
})
</script>

<template>
  <figure class="chart" tabindex="0" aria-label="図">
    <div v-if="svg" class="chart-svg" :style="{ '--w': `${width}px` }" v-html="svg" />
    <div v-show="!svg" ref="source" class="chart-source"><slot /></div>
  </figure>
</template>
