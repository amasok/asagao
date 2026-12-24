<script setup>
// 本文の画像を押すと、画面いっぱいに出す。
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vitepress'

const route = useRoute()
const dialog = ref()
const image = ref(null)
const selector = '.vp-doc img, .home-shot img'

async function open(img) {
  image.value = { src: img.currentSrc || img.src, alt: img.alt }
  await nextTick()
  dialog.value.showModal()
}
function onClick(e) {
  const img = e.target.closest?.(selector)
  if (img && !img.closest('a')) open(img)
}
function onKey(e) {
  if ((e.key === 'Enter' || e.key === ' ') && e.target.matches?.(selector)) {
    e.preventDefault()
    open(e.target)
  }
}
// キーボードでも開けるようにする。
const mark = () =>
  nextTick(() => {
    for (const img of document.querySelectorAll(selector)) {
      if (img.closest('a')) continue
      img.tabIndex = 0
      img.setAttribute('role', 'button')
      img.title = '押すと大きく見られます'
    }
  })

onMounted(() => {
  document.addEventListener('click', onClick)
  document.addEventListener('keydown', onKey)
  mark()
})
onUnmounted(() => {
  document.removeEventListener('click', onClick)
  document.removeEventListener('keydown', onKey)
})
watch(
  () => route.data,
  () => {
    dialog.value?.close()
    mark()
  },
  { flush: 'post' },
)
</script>

<template>
  <dialog ref="dialog" class="zoom" aria-label="画像" @click="dialog.close()" @close="image = null">
    <template v-if="image">
      <div class="zoom-scroll"><img :src="image.src" :alt="image.alt" /></div>
      <button type="button" autofocus>閉じる</button>
    </template>
  </dialog>
</template>
