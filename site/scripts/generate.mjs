// docs/*.md と site/content/*.md から、VitePress が読むページ (site/src/) と、左の一覧などのデータ
// (.vitepress/generated.json) を作る。docs/ は読むだけで、書き換えない。
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { groups, keySheet, keyStyle, linkFixes, skipped } from '../pages.mjs'
import { assign, firstParagraph, keysOf, parse, plain, pngSize, repo, rewrite, rewriteLine, slug, tables } from './lib.mjs'

const site = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const docsDir = path.join(site, '..', 'docs')
const outDir = path.join(site, 'src')
const problems = []
const usedFixes = new Set()

// 1. 文書を読む。
const docs = new Map()
for (const name of fs.readdirSync(docsDir).filter((f) => f.endsWith('.md')).sort()) {
  docs.set(name, parse(fs.readFileSync(path.join(docsDir, name), 'utf8'), name))
}

// 2. 表のページを、上から順の一覧にする (crumbs は「現在地」に出すまとまりの名前)。
const pages = []
const walk = (items, crumbs) => {
  for (const item of items) {
    if (item.items) walk(item.items, [...crumbs, item.title])
    else pages.push(Object.assign(item, { crumbs }))
  }
}
for (const group of groups) walk(group.items, [group.title])
const twice = pages.find((p, i) => pages.some((q, j) => j < i && q.path === p.path))
if (twice) throw new Error(`site/pages.mjs: ${twice.path} が 2 つあります`)

// 3. 見出しをページに割り当てる。
const plans = new Map()
for (const [name, doc] of docs) {
  if (skipped.includes(name)) continue
  const own = pages.filter((p) => p.src === name)
  if (!own.length) {
    // 新しい文書。1 ページとして「そのほか」に出す。
    console.warn(`::warning::docs/${name} が site/pages.mjs にありません。「そのほか」に出します`)
    const page = { path: name.replace(/\.md$/, ''), src: name, take: '*', crumbs: ['そのほか'] }
    addToGroup('そのほか', page)
    own.push(page)
  }
  let plan = assign(doc, own)
  const left = plan.left.filter((s) => !s.under)
  if (left.length) {
    const names = left.map((s) => `「${s.text}」`).join('')
    console.warn(`::warning::docs/${name} の見出し${names}が site/pages.mjs にありません。「そのほか」のページに出します`)
    const page = {
      path: `${name.replace(/\.md$/, '')}/others`,
      src: name,
      title: `${plain(doc.title)}: そのほか`,
      take: left.map((s) => (s.parent ? `${s.parent.text} > ${s.text}` : s.text)),
      crumbs: ['そのほか'],
    }
    addToGroup('そのほか', page)
    plan = assign(doc, [...own, page])
  }
  plans.set(name, plan)
}
for (const page of pages) {
  if (page.src && !docs.has(page.src)) throw new Error(`site/pages.mjs: docs/${page.src} がありません`)
}

function addToGroup(title, page) {
  let group = groups.find((g) => g.title === title)
  if (!group) groups.push((group = { title, items: [] }))
  group.items.push(page)
  pages.push(page)
}

const urlOf = (page) => `/${page.path.replace(/(^|\/)index$/, '$1')}`
const isSingle = (page, entry) => !entry.intro && entry.blocks.length === 1

// 4. リンクの付け替え。
/** 文書のリンク (name を起点にした url) を、サイトの中の場所か GitHub の URL にする。 */
function resolver(name, where) {
  return (url) => {
    if (/^[a-z][a-z0-9+.-]*:/i.test(url)) return url
    const [file, hash = ''] = url.split('#')
    if (/^images\/[\w.-]+$/.test(file)) {
      if (!fs.existsSync(path.join(docsDir, file))) problems.push(`${where}: 画像 ${file} がありません`)
      return `/${file}`
    }
    const target = file || name
    let id = decodeURIComponent(hash)
    const fix = `${target}#${id}`
    if (Object.hasOwn(linkFixes, fix)) {
      id = linkFixes[fix]
      usedFixes.add(fix)
    }
    if (plans.has(target)) return sitePlace(target, id, `${where}: ${url}`)
    if (skipped.includes(target)) return '/'
    // docs/design/・docs/en/・リポジトリのほかのファイル。
    const real = path.normalize(path.join('docs', target))
    const full = path.join(site, '..', real)
    if (real.startsWith('..') || !fs.existsSync(full)) {
      problems.push(`${where}: リンク先 ${url} がありません`)
      return url
    }
    const kind = fs.statSync(full).isDirectory() ? 'tree' : 'blob'
    return `${repo}/${kind}/main/${real}${hash ? `#${hash}` : ''}`
  }
}

function sitePlace(name, id, where) {
  const plan = plans.get(name)
  const doc = docs.get(name)
  if (!id || id === doc.titleId) return urlOf([...plan.pages].find(([, e]) => e.intro)[0])
  const section = doc.sections.find((s) => s.id === id)
  if (!section) {
    problems.push(`${where}: 見出し #${id} が docs/${name} にありません`)
    return '/'
  }
  const page = plan.owner.get(section)
  const entry = plan.pages.get(page)
  if (entry.holds.includes(section) || (isSingle(page, entry) && entry.blocks[0] === section)) return urlOf(page)
  return `${urlOf(page)}#${id}`
}

// 5. ページを書く。
fs.rmSync(outDir, { recursive: true, force: true })
fs.mkdirSync(path.join(outDir, 'public', 'images'), { recursive: true })

const heading = (level, text, id, resolve) => `${'#'.repeat(Math.min(level, 6))} ${rewriteLine(text, resolve)} {#${id}}`

function render(page) {
  const doc = docs.get(page.src)
  const plan = plans.get(page.src)
  const entry = plan.pages.get(page)
  const resolve = resolver(page.src, `docs/${page.src}`)
  const single = isSingle(page, entry)
  const out = []
  let title
  let first
  if (entry.intro) {
    title = doc.title
    first = doc.intro
    out.push(heading(1, title, doc.titleId, resolve), '', ...rewrite(doc.intro, resolve))
  } else if (single) {
    title = page.title ?? entry.blocks[0].text
    first = entry.blocks[0].body
  } else {
    if (!page.title) throw new Error(`site/pages.mjs: ${page.path} に title が要ります`)
    title = page.title
    first = entry.blocks[0].body
    out.push(`# ${title}`, '')
  }
  const emit = (section, delta) => {
    const text = single && section === entry.blocks[0] ? title : section.text
    out.push(heading(section.level + delta, text, section.id, resolve), ...rewrite(section.body, resolve))
    for (const child of section.children) if (plan.owner.get(child) === page && !entry.blocks.includes(child)) emit(child, delta)
  }
  for (const block of entry.blocks) emit(block, (single ? 1 : 2) - block.level)
  const anchor = single ? `#${entry.blocks[0].id}` : entry.intro ? '' : `#${entry.blocks[0].id}`
  return {
    title: plain(title),
    description: firstParagraph(first) || firstParagraph(entry.blocks.flatMap((b) => [...b.body, '', ...b.children.flatMap((c) => c.body)])),
    source: `${repo}/blob/main/docs/${page.src}${anchor}`,
    keys: keyStyle[page.src] ?? 'few',
    body: out.join('\n'),
  }
}

/** content/*.md (サイトだけのページ)。リンクは docs/ から見た形で書く (例: tui.md#詳細)。/ で始まるものはそのまま。 */
function renderContent(page) {
  const file = path.join(site, 'content', page.content)
  const text = fs.readFileSync(file, 'utf8')
  const where = `site/content/${page.content}`
  const base = resolver('README.md', where)
  const resolve = (url) => (/^[/#]/.test(url) ? url : base(url))
  const title = /^# (.+)$/m.exec(text)?.[1]
  if (!title) throw new Error(`${where}: # の見出しがありません`)
  // 自分で書くページは、部品 (<RowFilter />) を使うのでタグを逃がさない。
  let lines = rewrite(text.split('\n'), resolve, (t) => t)
  if (page.content === 'keys.md') {
    const at = lines.indexOf('<!-- keys -->')
    if (at < 0) throw new Error(`${where}: <!-- keys --> の行がありません`)
    lines = [...lines.slice(0, at), ...keyPage(), ...lines.slice(at + 1)]
  }
  return {
    title: plain(title),
    description: firstParagraph(text.split('\n')),
    source: `${repo}/blob/main/${page.content === 'keys.md' ? `docs/${keySheet.src}#キー操作` : `site/content/${page.content}`}`,
    keys: 'all',
    body: lines.join('\n'),
  }
}

/** docs/tui.md の「キー」の表を集めて、早見表にする。 */
function keyPage() {
  const doc = docs.get(keySheet.src)
  const resolve = resolver(keySheet.src, `docs/${keySheet.src}`)
  const inside = (s, names) => Boolean(s) && (names.includes(s.text) || inside(s.parent, names))
  const found = new Map()
  for (const section of doc.sections) {
    if (inside(section, keySheet.except)) continue
    const all = tables(section.body)
    const own = all.filter((t) => /キー$/.test(t.header[0]) || (t.header[0] === '組' && /`space /.test(t.rows[0][0])))
    // 1 列目がどれもキーなのに、列の名前がちがう表は、黙って外さない。
    for (const t of all) {
      const isKeys = t.rows.every(([c]) => /^`[^`]+`/.test(c) && keysOf(/^`([^`]+)`/.exec(c)[1], 'all'))
      if (isKeys && !own.includes(t)) console.warn(`::warning::docs/${keySheet.src} の「${section.text}」の表 (1 列目は「${t.header[0]}」) は、キーの早見表に入りません`)
    }
    if (own.length && found.has(section.text)) throw new Error(`docs/${keySheet.src}: 「${section.text}」の見出しが 2 つあり、どちらにもキーの表があります`)
    if (own.length) found.set(section.text, { section, own })
  }
  const listed = new Set(keySheet.groups.flatMap((g) => g.from))
  for (const name of listed) if (!found.has(name)) throw new Error(`site/pages.mjs: keySheet の「${name}」に、キーの表がありません`)
  const others = [...found.keys()].filter((name) => !listed.has(name))
  if (others.length) console.warn(`::warning::キーの表のある見出し「${others.join('」「')}」が keySheet にありません。「そのほかの画面」に出します`)
  const out = []
  const sheet = [...keySheet.groups, ...(others.length ? [{ title: 'そのほかの画面', from: others }] : [])]
  for (const group of sheet) {
    out.push(`## ${group.title} {#${slug(group.title)}}`, '')
    for (const name of group.from) {
      const { section, own } = found.get(name)
      const place = sitePlace(keySheet.src, section.id, 'keys')
      out.push(`### ${rewriteLine(section.text, resolve)} {#key-${section.id}}`, '', `[くわしい説明](${place})`, '')
      for (const table of own) {
        const row = (cells) => `| ${cells.map((c) => rewriteLine(c, resolve)).join(' | ')} |`
        out.push(row(table.header), `|${table.header.map(() => '---|').join('')}`, ...table.rows.map(row), '')
      }
    }
  }
  return out
}

const sources = {}
for (const page of pages) {
  const made = page.content ? renderContent(page) : render(page)
  const front = {
    title: made.title,
    description: made.description,
    source: made.source,
    keys: made.keys,
    crumbs: page.crumbs,
    ...(page.content ? { wide: true, pageClass: `page-${page.path}` } : {}),
  }
  const file = path.join(outDir, `${page.path}.md`)
  fs.mkdirSync(path.dirname(file), { recursive: true })
  const yaml = Object.entries(front).map(([k, v]) => `${k}: ${JSON.stringify(v)}`)
  fs.writeFileSync(file, `---\n${yaml.join('\n')}\n---\n\n${made.body}\n`)
  if (page.src) sources[`${page.path}.html`] = page.src // check.mjs が、文書ごとに本文を探すのに使う
  page.text = page.nav ?? made.title
}
fs.copyFileSync(path.join(site, 'content', 'index.md'), path.join(outDir, 'index.md'))

// 6. 画像。大きさは、読み込みの前に場所を空けておくために渡す。
const images = {}
const pngs = fs.readdirSync(path.join(docsDir, 'images')).filter((f) => f.endsWith('.png'))
for (const file of pngs) {
  const data = fs.readFileSync(path.join(docsDir, 'images', file))
  fs.writeFileSync(path.join(outDir, 'public', 'images', file), data)
  images[`/images/${file}`] = pngSize(data)
}
fs.copyFileSync(path.join(site, 'content', 'logo.svg'), path.join(outDir, 'public', 'logo.svg'))

if (problems.length) {
  for (const p of [...new Set(problems)]) console.error(`::error::${p}`)
  process.exit(1)
}

for (const fix of Object.keys(linkFixes)) {
  if (!usedFixes.has(fix)) console.warn(`::warning::site/pages.mjs の linkFixes の ${fix} は、もう使われていません。消してください`)
}

// 7. 左の一覧。
const sidebar = (items, depth = 0) =>
  items.map((item) =>
    item.items
      ? { text: item.title, collapsed: true, items: sidebar(item.items, depth + 1) }
      : { text: item.text, link: urlOf(item) },
  )
const menu = sidebar(groups)
menu[0].collapsed = false
fs.writeFileSync(path.join(site, '.vitepress', 'generated.json'), JSON.stringify({ sidebar: menu, images, sources }, null, 1))
console.log(`${pages.length + 1} ページを作りました`)
