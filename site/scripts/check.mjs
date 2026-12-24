// できたサイト (.vitepress/dist) を確かめる。npm run build の最後に動く。
//   1. docs/*.md の見出しと本文が、どこかのページに全部ある
//   2. サイトの中のリンク・見出しへのリンク・画像が切れていない
//   3. ページを開くだけで外へつながるもの (外のスクリプト・字・画像) が無い
//   4. ローカルのパスやトークンに見える文字が、docs/ と site/content/ に無いのに混ざっていない
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { skipped } from '../pages.mjs'
import { cells, parse, plain, scan } from './lib.mjs'

const site = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const docsDir = path.join(site, '..', 'docs')
const dist = path.join(site, '.vitepress', 'dist')
const base = '/asagao/'
const errors = []

const files = fs.readdirSync(dist, { recursive: true }).map((f) => f.split(path.sep).join('/'))
const html = new Map(files.filter((f) => f.endsWith('.html')).map((f) => [f, fs.readFileSync(path.join(dist, f), 'utf8')]))

const entities = { amp: '&', lt: '<', gt: '>', quot: '"', nbsp: ' ', '#39': "'" }
const decode = (s) =>
  s.replace(/&(?:#x([0-9a-f]+)|#(\d+)|(\w+|#39));/gi, (all, hex, dec, name) =>
    hex ? String.fromCodePoint(parseInt(hex, 16)) : dec ? String.fromCodePoint(Number(dec)) : (entities[name] ?? all),
  )
const letters = (s) => s.normalize('NFKC').replace(/[^\p{L}\p{N}]/gu, '')

// 1. 本文。記号と空白を除いた文字の並びで比べる (表の区切りや強調の記号に左右されないように)。
// ほかの文書の同じ文に当たって通らないように、元の文書ごとに、そこから作ったページの中だけを探す。
const { sources } = JSON.parse(fs.readFileSync(path.join(site, '.vitepress', 'generated.json'), 'utf8'))
const pagesOf = (name) => [...html].filter(([f]) => sources[f] === name).map(([, h]) => h)
const textOf = (h) => {
  const body = /<main class="main"[^>]*>([^]*?)<\/main>/.exec(h)?.[1] ?? ''
  const alts = [...body.matchAll(/<img[^>]* alt="([^"]*)"/g)].map((m) => decode(m[1])).join('\n')
  const crumbs = [...(/<nav class="crumbs"[^]*?<\/nav>/.exec(h)?.[0] ?? '').matchAll(/<li[^>]*>([^<]*)</g)].map((m) => decode(m[1])).join('\n')
  return letters(`${decode(body.replace(/<[^>]*>/g, ''))}\n${alts}\n${crumbs}`)
}
let checked = 0
for (const name of fs.readdirSync(docsDir).filter((f) => f.endsWith('.md') && !skipped.includes(f))) {
  const source = fs.readFileSync(path.join(docsDir, name), 'utf8')
  const doc = parse(source, name)
  const own = pagesOf(name)
  const main = own.map(textOf).join('\n')
  const ids = new Set(own.flatMap((h) => [...h.matchAll(/<h[1-6] id="([^"]*)"/g)].map((m) => decode(m[1]))))
  for (const s of doc.sections) {
    const empty = s.body.every((l) => !l.trim())
    if (!ids.has(s.id) && !(empty && main.includes(letters(plain(s.text))))) errors.push(`docs/${name}:${s.line}: 見出し「${s.text}」がどのページにもありません`)
  }
  for (const { index, line, code } of scan(source.split('\n'))) {
    if (code && /^\s*(`{3,}|~{3,})/.test(line)) continue
    // 表はセルごと、ほかは 1 行ごと。囲みの印 ([!NOTE]) は見出しに変わるので除く。
    const parts = code ? [line] : /^\s*\|/.test(line) ? cells(line) : [line.replace(/^\s*>\s*\[![A-Z]+\]\s*$/, '').replace(/^\s*\d+\.\s/, '')]
    for (const part of parts) {
      const want = letters(code ? part : plain(part))
      if (!want) continue
      checked++
      if (!main.includes(want)) errors.push(`docs/${name}:${index + 1}: 本文がどのページにもありません: ${part.trim().slice(0, 60)}`)
    }
  }
}

// 2. リンク。
const has = (url) => {
  const p = decodeURIComponent(url.slice(base.length)).replace(/[?#].*$/, '')
  return [p, `${p}.html`, `${p}index.html`].find((c) => c && files.includes(c) && fs.statSync(path.join(dist, c)).isFile())
}
const anchors = new Map([...html].map(([f, h]) => [f, new Set([...h.matchAll(/\sid="([^"]+)"/g)].map((m) => decode(m[1])))]))
let links = 0
for (const [file, h] of html) {
  for (const [, tag, attrs] of h.matchAll(/<(a|img|link|script)\b([^>]*)>/g)) {
    const raw = /\s(?:href|src)="([^"]*)"/.exec(attrs)?.[1]
    if (raw === undefined) continue
    const url = decode(raw)
    if (/^(?:https?:|mailto:)/.test(url)) {
      if (tag !== 'a' && !/rel="canonical"/.test(attrs)) errors.push(`${file}: 外から読み込みます: ${url}`)
      continue
    }
    links++
    const target = url.startsWith('#') ? file : url.startsWith(base) ? has(url) : null
    const hash = decodeURIComponent(url.split('#')[1] ?? '')
    if (!target) errors.push(`${file}: リンク先がありません: ${url}`)
    else if (hash && !anchors.get(target)?.has(hash)) errors.push(`${file}: リンク先の見出しがありません: ${url}`)
  }
}

// 3. 外の字・スクリプト。
for (const f of files.filter((f) => f.endsWith('.css'))) {
  const css = fs.readFileSync(path.join(dist, f), 'utf8')
  for (const [m] of css.matchAll(/(?:url\(|@import)\s*["']?(?:https?:)?\/\/[^)"']+/g)) errors.push(`${f}: 外から読み込みます: ${m}`)
}

// 4. 混ざってはいけない文字。例として docs/ に書いてあるパス (/Users/me・/Users/you) は除く。
const secrets = [/\/(?:Users|home)\/(?!me\b|you\b|runner\b)[\w.-]+/g, /\bgh[pousr]_[A-Za-z0-9]{20,}/g, /\bgithub_pat_\w{20,}/g, /\b[12]\/\d{10,}[/:][0-9a-f:]{20,}/g]
for (const f of files.filter((f) => /\.(?:html|js|css|json|xml|svg|txt)$/.test(f))) {
  const text = fs.readFileSync(path.join(dist, f), 'utf8')
  for (const re of secrets) for (const [m] of text.matchAll(re)) errors.push(`${f}: ローカルのパスかトークンに見えます: ${m.slice(0, 40)}`)
}

if (errors.length) {
  for (const e of [...new Set(errors)].slice(0, 60)) console.error(`::error::${e}`)
  console.error(`${new Set(errors).size} 件の問題があります`)
  process.exit(1)
}
console.log(`確かめました: ${html.size} ページ、本文 ${checked} か所、リンク ${links} 本`)
