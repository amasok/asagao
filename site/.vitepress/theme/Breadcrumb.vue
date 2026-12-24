<script setup>
import { useData, withBase } from 'vitepress'
const { frontmatter } = useData()
</script>

<template>
  <nav v-if="frontmatter.crumbs" class="crumbs" aria-label="現在地">
    <ol>
      <li><a :href="withBase('/')">トップ</a></li>
      <li v-for="name in frontmatter.crumbs" :key="name">{{ name }}</li>
      <li aria-current="page">{{ frontmatter.title }}</li>
    </ol>
  </nav>
</template>
