<script setup>
// 表の行を、打った言葉で絞り込む (キーの早見表と、やりたいことから探す)。表そのものは本文にあり、
// スクリプトが無くても読める。1 文字か ctrl+… なら、最初の列のキーと、
// 大文字と小文字を区別して合わせる。「s s」のような続けて押すキーは、行のどこかにあるキーの並びと丸ごと合わせる。
import { nextTick, onMounted, ref, watch } from 'vue'

defineProps({ placeholder: String, jump: Boolean })

const root = ref()
const query = ref('')
const count = ref(null)
const groups = ref([])
let blocks = []

const title = (el) => el.firstChild.textContent.trim()
const keysIn = (el) => [...el.querySelectorAll('.keys')].map((k) => [...k.children].map((x) => x.textContent).join(' '))
const fold = (s) => s.normalize('NFKC').toLowerCase().replace(/\s+/g, ' ')

onMounted(async () => {
  await nextTick()
  // 見出し (h2・h3) ごとに、次の見出しまでの要素をまとめる。
  let h2 = null
  let block = null
  for (let el = root.value.nextElementSibling; el; el = el.nextElementSibling) {
    if (el.tagName === 'H2') {
      h2 = { head: el, title: title(el), blocks: [] }
      block = { heads: [], rest: [], rows: [], h2 }
      h2.blocks.push(block)
      blocks.push(block)
      groups.value.push({ id: el.id, title: h2.title })
    } else if (el.tagName === 'H3') {
      block = { heads: [el], title: title(el), rest: [], rows: [], h2 }
      h2?.blocks.push(block)
      blocks.push(block)
    } else if (block) {
      block.rest.push(el)
      for (const tr of el.querySelectorAll('tbody tr')) {
        block.rows.push({
          tr,
          table: el,
          // 見出しの言葉でも当たるようにする (「ボード」で、ボードのキーが全部出る)。
          text: fold([h2?.title, block.title, tr.textContent].join(' ')),
          keys: keysIn(tr.cells[0]),
          sequences: keysIn(tr),
        })
      }
    }
  }
  const q = new URLSearchParams(location.search).get('q')
  if (q) query.value = q
})

watch(query, (value) => {
  const raw = value.trim()
  const isKey = /^[!-~]$|^(ctrl|shift)\+.$/i.test(raw)
  const words = fold(raw).split(' ').filter(Boolean)
  const sequence = raw.split(/\s+/).join(' ')
  const isSequence = sequence.includes(' ') && blocks.some((b) => b.rows.some((r) => r.sequences.includes(sequence)))
  const hit = (row) => {
    if (!raw) return true
    if (isSequence) return row.sequences.includes(sequence)
    if (isKey && row.keys.length) {
      return row.keys.some((k) => k === raw || (raw.length > 1 && k.toLowerCase() === raw.toLowerCase()))
    }
    return words.every((w) => row.text.includes(w))
  }
  let shown = 0
  for (const block of blocks) {
    let any = false
    const tables = new Map()
    for (const row of block.rows) {
      const ok = hit(row)
      row.tr.hidden = !ok
      if (ok) shown++
      any ||= ok
      tables.set(row.table, tables.get(row.table) || ok)
    }
    block.any = any
    for (const el of [...block.heads, ...block.rest]) el.hidden = Boolean(raw) && !any
    for (const [table, ok] of tables) table.hidden = !ok
  }
  for (const h2 of new Set(blocks.map((b) => b.h2))) if (h2) h2.head.hidden = Boolean(raw) && !h2.blocks.some((b) => b.any)
  count.value = raw ? shown : null
})
</script>

<template>
  <div ref="root" class="filter">
    <div class="filter-box">
      <input v-model="query" type="search" :placeholder="placeholder" aria-label="絞り込む" autocomplete="off" autocapitalize="off" spellcheck="false" />
      <span class="filter-count" role="status">{{ count === null ? '' : count ? `${count} 件` : '見つかりません' }}</span>
    </div>
    <nav v-if="jump && groups.length && count === null" class="filter-jump" aria-label="分類">
      <a v-for="g in groups" :key="g.id" :href="`#${g.id}`">{{ g.title }}</a>
    </nav>
  </div>
</template>
