import fs from 'node:fs'
import { defineConfig } from 'vitepress'
import { markdownRules } from './markdown.mjs'
import { searchOptions } from './search.mjs'

// npm run generate が作る (左の一覧・画像の大きさ・ページの題)。
const generated = JSON.parse(fs.readFileSync(new URL('./generated.json', import.meta.url), 'utf8'))

const base = '/asagao/'
const home = `https://amasok.github.io${base}`
const repo = 'https://github.com/amasok/asagao'

export default defineConfig({
  lang: 'ja',
  title: 'asagao の使い方',
  titleTemplate: ':title | asagao の使い方',
  description: 'ターミナルで Asana を扱う asagao の使い方',
  base,
  srcDir: 'src',
  cleanUrls: true,
  sitemap: { hostname: home },
  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: `${base}logo.svg` }],
    ['meta', { name: 'theme-color', content: '#5b50d6' }],
  ],
  transformHead({ pageData, title, description }) {
    if (pageData.isNotFound) return [['meta', { name: 'robots', content: 'noindex' }]]
    const url = home + pageData.relativePath.replace(/(^|\/)index\.md$/, '$1').replace(/\.md$/, '')
    return [
      ['link', { rel: 'canonical', href: encodeURI(url) }],
      ['meta', { property: 'og:type', content: 'website' }],
      ['meta', { property: 'og:site_name', content: 'asagao の使い方' }],
      ['meta', { property: 'og:locale', content: 'ja_JP' }],
      ['meta', { property: 'og:title', content: title }],
      ['meta', { property: 'og:description', content: description }],
      ['meta', { property: 'og:url', content: encodeURI(url) }],
      ['meta', { property: 'og:image', content: `${home}images/tui.png` }],
      ['meta', { name: 'twitter:card', content: 'summary_large_image' }],
    ]
  },
  markdown: {
    theme: { light: 'github-light', dark: 'github-dark' },
    image: { lazyLoading: true },
    codeCopyButtonTitle: 'コピー',
    container: {
      infoLabel: '補足',
      noteLabel: '補足',
      tipLabel: 'ヒント',
      importantLabel: '大事なこと',
      warningLabel: '注意',
      cautionLabel: '警告',
      dangerLabel: '警告',
      detailsLabel: 'くわしく',
    },
    config: (md) => markdownRules(md, generated.images),
  },
  themeConfig: {
    logo: { src: '/logo.svg', alt: '' },
    siteTitle: 'asagao',
    nav: [
      { text: 'はじめる', link: '/start' },
      { text: 'やりたいことから', link: '/howto' },
      { text: 'キーの早見表', link: '/keys' },
      { text: '困ったとき', link: '/help' },
    ],
    sidebar: generated.sidebar,
    socialLinks: [{ icon: 'github', link: repo, ariaLabel: 'GitHub のリポジトリ' }],
    outline: { level: [2, 3], label: 'このページの目次' },
    docFooter: { prev: '前のページ', next: '次のページ' },
    editLink: {
      pattern: ({ frontmatter }) => frontmatter.source,
      text: 'このページの元を GitHub で見る',
    },
    externalLinkIcon: true,
    darkModeSwitchLabel: '明るさ',
    lightModeSwitchTitle: '明るい画面にする',
    darkModeSwitchTitle: '暗い画面にする',
    sidebarMenuLabel: '目次',
    returnToTopLabel: '先頭に戻る',
    skipToContentLabel: '本文へ移る',
    notFound: {
      title: 'ページが見つかりません',
      quote: '場所が変わったか、アドレスが違うようです。上の検索か、「やりたいことから」で探してください。',
      linkLabel: 'トップへ戻る',
      linkText: 'トップへ戻る',
    },
    search: { provider: 'local', options: searchOptions },
  },
  vite: {
    build: { chunkSizeWarningLimit: 6000 },
  },
})
