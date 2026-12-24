// docs/*.md を読んで、見出しの木にし、ページに組み立てるための部品。Node の標準ライブラリだけを使う。

export const repo = 'https://github.com/amasok/asagao'

/** 行を、``` の中かどうかと一緒に返す。 */
export function* scan(lines) {
  let fence = null
  for (const [index, line] of lines.entries()) {
    const m = /^\s*(`{3,}|~{3,})(.*)$/.exec(line)
    if (fence) {
      const closes = m && m[1][0] === fence[0] && m[1].length >= fence.length && !m[2].trim()
      yield { index, line, code: true }
      if (closes) fence = null
    } else if (m) {
      fence = m[1]
      yield { index, line, code: true }
    } else {
      yield { index, line, code: false }
    }
  }
  if (fence) throw new Error('``` が閉じていません')
}

/** 行を、文字と `コード` に分ける: [{ code, text }]。コードの text は ` も含む。 */
export function segments(line) {
  const out = []
  let text = ''
  const push = (code, part) => part && out.push({ code, text: part })
  for (let i = 0; i < line.length; ) {
    if (line[i] === '\\' && i + 1 < line.length) {
      text += line.slice(i, i + 2)
      i += 2
      continue
    }
    if (line[i] !== '`') {
      text += line[i++]
      continue
    }
    const run = /^`+/.exec(line.slice(i))[0]
    let end = i + run.length
    for (;;) {
      end = line.indexOf('`', end)
      if (end < 0) break
      const other = /^`+/.exec(line.slice(end))[0]
      if (other.length === run.length) break
      end += other.length
    }
    if (end < 0) {
      text += run
      i += run.length
      continue
    }
    push(false, text)
    text = ''
    push(true, line.slice(i, end + run.length))
    i = end + run.length
  }
  push(false, text)
  return out
}

/** コードの外の文字だけに fn を当てる。 */
export const outsideCode = (line, fn) =>
  segments(line)
    .map((s) => (s.code ? s.text : fn(s.text)))
    .join('')

/** Markdown の行から、画面に出る文字だけを取り出す。 */
export function plain(line) {
  // コードの中はそのまま残すので、いったん印に置き換えておく。
  const codes = []
  const masked = segments(line)
    .map((s) => (s.code ? `\uE000${codes.push(s.text) - 1}\uE001` : s.text))
    .join('')
  return masked
    .replace(/!?\[((?:[^\]\\]|\\.)*)\]\([^)\s]*\)/g, '$1')
    .replace(/<\/?(?:sub|br|kbd)\s*\/?>/g, '')
    .replace(/\*\*/g, '')
    .replace(/\\([^\w\s])/g, '$1')
    .replace(/\uE000(\d+)\uE001/g, (_, i) => codes[i].replace(/^(`+) ?([^]*?) ?\1$/, '$2'))
    .trim()
}

/** GitHub と同じ見出しの id。同じ id が続くと -1、-2 を付ける (seen に数を持つ)。 */
export function slug(text, seen) {
  const base = plain(text)
    .toLowerCase()
    .replace(/[^\p{L}\p{M}\p{N}\p{Pc}\- ]/gu, '')
    .replace(/ /g, '-')
  if (!seen) return base
  let id = base
  while (seen.has(id)) {
    const n = seen.get(base) + 1
    seen.set(base, n)
    id = `${base}-${n}`
  }
  seen.set(id, 0)
  return id
}

/**
 * 文書を見出しの木にする。
 * { title, intro: 行[], sections: [{ level, text, id, body: 行[], children, parent }] }。
 * sections は文書の順の平らな一覧。body は、次の見出しまでの行 (下の見出しは含まない)。
 */
export function parse(source, name = '') {
  const lines = source.replace(/\r\n/g, '\n').split('\n')
  const seen = new Map()
  const doc = { name, title: '', titleId: '', intro: [], sections: [] }
  let current = null
  const open = []
  for (const { index, line, code } of scan(lines)) {
    const m = code ? null : /^(#{1,6})\s+(.+?)\s*#*\s*$/.exec(line)
    if (!m) {
      ;(current ? current.body : doc.intro).push(line)
      continue
    }
    const level = m[1].length
    const id = slug(m[2], seen)
    if (level === 1) {
      if (doc.title || current) throw new Error(`${name}:${index + 1}: # の見出しが 2 つあります`)
      doc.title = m[2]
      doc.titleId = id
      continue
    }
    while (open.length && open.at(-1).level >= level) open.pop()
    const parent = open.at(-1) ?? null
    current = { level, text: m[2], id, body: [], children: [], parent, line: index + 1 }
    parent?.children.push(current)
    open.push(current)
    doc.sections.push(current)
  }
  if (!doc.title) throw new Error(`${name}: # の見出しがありません`)
  return doc
}

export const blank = (lines) => lines.every((l) => !l.trim())

/**
 * 分け方の表のページに、文書の見出しを割り当てる。
 * 返すのは Map<ページ, { intro, blocks: [見出し...], holds: [見出し...] }> と、どのページにも入らなかった見出し。
 */
export function assign(doc, pages) {
  const find = (name) => {
    const [text, parent] = name.split(' > ').reverse()
    const hits = doc.sections.filter((s) => s.text === text && (!parent || s.parent?.text === parent))
    if (hits.length !== 1) {
      throw new Error(
        `${doc.name}: 見出し「${name}」が${hits.length ? ` ${hits.length} つあります` : 'ありません'}。site/pages.mjs を直してください`,
      )
    }
    return hits[0]
  }
  const owner = new Map()
  const result = new Map()
  const claim = (section, page) => {
    if (owner.has(section)) throw new Error(`${doc.name}: 見出し「${section.text}」を 2 つのページが取っています`)
    owner.set(section, page)
  }
  for (const page of pages) {
    const entry = { intro: false, blocks: [], holds: [] }
    result.set(page, entry)
    if (page.take === '*') {
      entry.intro = true
      entry.blocks = doc.sections.filter((s) => !s.parent)
    } else {
      entry.intro = Boolean(page.intro)
      entry.blocks = page.take.map(find)
      entry.holds = (page.holds ?? []).map(find)
    }
    for (const s of [...entry.blocks, ...entry.holds]) claim(s, page)
    for (const s of entry.holds) {
      if (!blank(s.body)) throw new Error(`${doc.name}: 見出し「${s.text}」に文があります。holds でなく take に入れてください`)
    }
  }
  if ([...result.values()].filter((e) => e.intro).length !== 1) {
    throw new Error(`${doc.name}: 題と最初の文 (intro) を入れるページは 1 つにしてください`)
  }
  // 下の見出しは、いちばん近い上の見出しと同じページに入る。holds の下は、自動では入れない。
  const held = new Set([...result.values()].flatMap((e) => e.holds))
  const left = []
  for (const s of doc.sections) {
    if (owner.has(s)) continue
    if (s.parent && owner.has(s.parent) && !held.has(s.parent)) owner.set(s, owner.get(s.parent))
    else left.push(s)
  }
  for (const s of left) if (s.parent && left.includes(s.parent)) s.under = true
  return { pages: result, owner, left }
}

const allowedTag = /^<\/?(?:sub|sup|br|kbd)\s*\/?>/i

/** コードの外の、HTML のタグに見える文字と {{ を、そのままの文字にする。 */
export function escapeText(text) {
  return text
    .replace(/<(?=[A-Za-z/!?])/g, (lt, at) => (allowedTag.test(text.slice(at)) ? lt : '&lt;'))
    .replace(/\{\{/g, '&#123;&#123;')
}

const isRow = (line) => /^\s*\|/.test(line)

/** 表の行の `a|b` は、Markdown ではセルの区切りになり、その先が消える。\\| に直して、全部を出す。 */
const fixRow = (line) =>
  isRow(line)
    ? segments(line)
        .map((s) => (s.code ? s.text.replace(/(?<!\\)\|/g, '\\|') : s.text))
        .join('')
    : line

/** 表の行をセルに分ける。セルは Markdown のまま。 */
export const cells = (row) =>
  fixRow(row)
    .trim()
    .replace(/^\|/, '')
    .replace(/(?<!\\)\|$/, '')
    .split(/(?<!\\)\|/)
    .map((c) => c.trim())

/** 行の中のリンクの先を resolve(url) で置き換え、タグに見える文字を escape で逃がす。 */
export function rewriteLine(line, resolve, escape = escapeText) {
  return outsideCode(fixRow(line), (text) =>
    escape(text).replace(/\]\(([^)\s]+)\)/g, (_, url) => `](${resolve(url)})`),
  )
}

export function rewrite(lines, resolve, escape) {
  return [...scan(lines)].map(({ line, code }) => (code ? line : rewriteLine(line, resolve, escape)))
}

/** ページの説明 (meta description) にする、最初の段落。 */
export function firstParagraph(lines, max = 110) {
  let found = []
  for (const { line, code } of scan(lines)) {
    const prose = !code && line.trim() && !/^\s*([|>#!<]|[-*] |\d+\. )/.test(line)
    if (prose) found.push(plain(line))
    else if (found.length) break
  }
  const text = found.join('')
  return text.length > max ? `${text.slice(0, max - 1)}…` : text
}

/** 本文の中の表を { header: [セル], rows: [[セル]] } で返す。セルは Markdown のまま。 */
export function tables(lines) {
  const out = []
  let rows = []
  const flush = () => {
    if (rows.length > 2) out.push({ header: cells(rows[0]), rows: rows.slice(2).map(cells) })
    rows = []
  }
  for (const { line, code } of scan(lines)) {
    if (!code && isRow(line)) rows.push(line)
    else flush()
  }
  flush()
  return out
}

const symbol = /^[!-/:-@[-`{-~]$/
const named = /^(?:enter|esc|tab|space|backspace|pgup|pgdn|shift|ctrl|Esc)$/
const chord = /^(?:ctrl|shift)\+(?:[!-~]|tab|enter|[↑↓←→])$/
const arrow = /^[↑↓←→]$/

/**
 * `x` のようなコードがキーなら、押す順の配列を返す。キーでなければ null。
 * around は同じ段落 (表ならセル) の文字。↑ は「未送信」の印でもあるので、↓ などと並ぶときだけキーにする。
 */
export function keysOf(code, style, around = '') {
  if (!style || /\s$|^\s/.test(code)) return null
  const parts = code.split(' ')
  if (parts.length > 4) return null
  for (const p of parts) {
    if (named.test(p) || chord.test(p)) continue
    if (arrow.test(p)) {
      if (!/↑[^]*↓|↓[^]*↑|←[^]*→/.test(around)) return null
      continue
    }
    if (/^[A-Za-z0-9]$/.test(p)) {
      if (style === 'few' && parts.length === 1) return null
      continue
    }
    if (!symbol.test(p)) return null
    if (style !== 'all' && !'!@?/'.includes(p)) return null
    if (style === 'few' && parts.length === 1) return null
  }
  if (parts.length === 1 && symbol.test(code) && /英数字|の前に|札の中の|囲|見出し（|頭の|文字を含む|付けずに/.test(around)) return null
  if (code === '[ ]' && /囲/.test(around)) return null
  return parts
}

/** 端末の画面を写した図か (枠の罫線や選択の縦棒があるか)。 */
export const isScreen = (code) => /[╭╰┏┗┌└│┃┊├]/.test(code)

const wide = /[\u1100-\u115f\u2e80-\u303e\u3041-\u33ff\u3400-\u4dbf\u4e00-\u9fff\uac00-\ud7a3\uf900-\ufaff\ufe30-\ufe6f\uff00-\uff60\uffe0-\uffe6]/

const escapeHtml = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')

/**
 * 端末の画面の図を、桁のそろう HTML にする。字の幅は端末と同じく、日本語は 2 桁、記号と罫線は 1 桁。
 * 使う人の等幅フォントに日本語や罫線が無くても、右の枠がずれないようにするため。
 */
export function screenHtml(code) {
  return code
    .split('\n')
    .map((line) =>
      line.replace(/([!-~ ]+)|([─━═]+)|([^!-~ ])/gu, (all, ascii, rule, ch) => {
        if (ascii) return escapeHtml(ascii)
        if (rule) return `<i style="width:${rule.length}ch">${rule}</i>`
        return `<i class="${wide.test(ch) ? 'w2' : 'w1'}">${escapeHtml(ch)}</i>`
      }),
    )
    .join('\n')
}

/** PNG の幅と高さ。 */
export function pngSize(buffer) {
  if (buffer.toString('latin1', 1, 4) !== 'PNG') return null
  return [buffer.readUInt32BE(16), buffer.readUInt32BE(20)]
}
