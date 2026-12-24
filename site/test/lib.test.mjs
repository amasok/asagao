import assert from 'node:assert/strict'
import test from 'node:test'
import { searchOptions, tokenize, tokenizeQuery } from '../.vitepress/search.mjs'
import { assign, cells, escapeText, isScreen, keysOf, parse, plain, rewriteLine, screenHtml, slug, tables } from '../scripts/lib.mjs'

test('見出しの id は GitHub と同じ', () => {
  // github.com が docs/ の見出しに付けた id から取ったもの。
  for (const [text, id] of [
    ['動いている TUI に開く先を渡す', '動いている-tui-に開く先を渡す'],
    ['レーンを付けて、レーンで渡す', 'レーンを付けてレーンで渡す'],
    ['道具の組（`--tools`）', '道具の組--tools'],
    ['`.asana.json`', 'asanajson'],
    ['ほかの操作（space）', 'ほかの操作space'],
    ['確認札を必須にする（`[write] require_confirm`）', '確認札を必須にするwrite-require_confirm'],
  ]) {
    assert.equal(slug(text), id)
  }
  const doc = parse('# 題\n## 設定\n## 設定\n### 設定\n')
  assert.deepEqual(doc.sections.map((s) => s.id), ['設定', '設定-1', '設定-2'])
})

test('コードの中の # は見出しにしない', () => {
  const doc = parse('# 題\n前\n## 1\n```sh\n# 注\n```\n   ```sh\n## 注\n   ```\n### 2\n後\n')
  assert.deepEqual(doc.sections.map((s) => s.text), ['1', '2'])
  assert.equal(doc.sections[1].parent, doc.sections[0])
})

const sample = () => parse('# 題\n前\n## A\na\n### A1\nx\n### A2\ny\n## B\n### B1\nz\n', 'x.md')

test('見出しは、いちばん近い上の見出しと同じページに入る', () => {
  const one = { path: 'one', take: ['A'], intro: true }
  const two = { path: 'two', take: ['A2', 'B1'], holds: ['B'] }
  const { owner, left } = assign(sample(), [one, two])
  assert.deepEqual([...owner].map(([s, p]) => `${s.text}:${p.path}`).sort(), ['A1:one', 'A2:two', 'A:one', 'B1:two', 'B:two'])
  assert.deepEqual(left, [])
})

test('表に無い見出しは left に残り、黙って落ちない', () => {
  const { left } = assign(sample(), [{ path: 'one', take: ['A'], intro: true }])
  assert.deepEqual(left.filter((s) => !s.under).map((s) => s.text), ['B'])
  const held = assign(sample(), [{ path: 'one', take: ['A'], holds: ['B'], intro: true }])
  assert.deepEqual(held.left.map((s) => s.text), ['B1'])
})

test('元の文書から消えた見出し・2 回取った見出し・文のある holds は失敗する', () => {
  assert.throws(() => assign(sample(), [{ path: 'one', take: ['C'], intro: true }]), /「C」がありません/)
  assert.throws(() => assign(sample(), [{ path: 'one', take: ['A'], intro: true }, { path: 'two', take: ['A'] }]), /2 つのページ/)
  assert.throws(() => assign(sample(), [{ path: 'one', take: ['B'], holds: ['A'], intro: true }]), /文があります/)
  assert.throws(() => assign(sample(), [{ path: 'one', take: ['A'] }]), /intro/)
})

test('リンクはコードの外だけを付け替え、タグに見える文字は残す', () => {
  const to = (url) => `/x/${url}`
  assert.equal(rewriteLine('[`a`](b.md#c) と `[d](e.md)`', to), '[`a`](/x/b.md#c) と `[d](e.md)`')
  assert.equal(escapeText('元: <gid> <sub>小</sub> {{x}}'), '元: &lt;gid> <sub>小</sub> &#123;&#123;x}}')
})

test('表の中の `a|b` は、セルの区切りにしない', () => {
  assert.equal(rewriteLine('| `--column due|none` だけ | `a\\|b` |', String), '| `--column due\\|none` だけ | `a\\|b` |')
  assert.deepEqual(cells('| `due|none` | b |'), ['`due\\|none`', 'b'])
  assert.deepEqual(tables(['   | キー | 動作 |', '   |---|---|', '   | `a` | 足す |']), [{ header: ['キー', '動作'], rows: [['`a`', '足す']] }])
})

test('画面に出る文字', () => {
  assert.equal(plain('[`.asana.json`](agents.md#x) と **`a``b`** \\`'), '.asana.json と a``b `')
})

test('キーだけを <kbd> にする', () => {
  assert.deepEqual(keysOf('space t d', 'all'), ['space', 't', 'd'])
  assert.deepEqual(keysOf('ctrl+o', 'few'), ['ctrl+o'])
  assert.equal(keysOf('task list', 'all'), null)
  assert.equal(keysOf('x', 'few'), null)
  assert.equal(keysOf('↑', 'all', '一覧の ↑ は、まだ送っていない'), null)
  assert.deepEqual(keysOf('↑', 'all', '↑ / ↓'), ['↑'])
  assert.equal(keysOf('-', 'all', 'レーンは英数字と - と _'), null)
})

test('端末の図は、日本語を 2 桁、罫線を 1 桁の幅にする', () => {
  assert.ok(isScreen('╭ a ─╮'))
  assert.ok(!isScreen('asagao sync'))
  assert.equal(screenHtml('│あ<──'), '<i class="w1">│</i><i class="w2">あ</i>&lt;<i style="width:2ch">──</i>')
})

test('検索の区切り方', () => {
  assert.deepEqual(tokenize('期日を ctrl+o で'), ['期日', '日を', 'ctrl+o', 'ctrl', 'で'])
  assert.deepEqual(tokenizeQuery('レーン ＣＴＲＬ+o'), ['レー', 'ーン', 'ctrl+o'])
  // 続けて打った語は、語の境目をまたいで区切らない。索引の「期日を変更する」に当たる。
  assert.deepEqual(tokenizeQuery('期日変更'), ['期日', '変'])
  assert.deepEqual(tokenizeQuery('期日を変えたい'), ['期日', '変'])
  for (const q of ['期日変更', '期日を変えたい', 'タスク削除']) {
    const index = tokenize('タスクの期日を変更する。タスクを削除する')
    assert.ok(tokenizeQuery(q).every((t) => index.some((i) => (t.length === 1 ? i.startsWith(t) : i === t))), q)
  }
  assert.deepEqual(tokenizeQuery('まとめて'), ['まと', 'とめ', 'めて'])
  // VitePress は関数を文字にしてブラウザに渡す。外の変数を使っていると、ブラウザでだけ壊れる。
  const { options, searchOptions: s } = searchOptions.miniSearch
  for (const [fn, args] of [
    [options.tokenize, ['期日']],
    [options.processTerm, ['a']],
    [s.tokenize, ['期日']],
    [s.processTerm, ['a']],
    [s.prefix, ['ab']],
    [s.boostDocument, ['/keys', 'a', { titles: [] }]],
  ]) {
    const copy = new Function(`return (${fn.toString()})`)()
    assert.deepEqual(copy(...args), fn(...args))
  }
})
