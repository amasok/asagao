// サイトの中だけで動く検索 (外部のサービスは使わない) の設定。
//
// 日本語は、続いた文字を 2 文字ずつに区切る (「期日を」→「期日」「日を」)。英数字は単語ごとで、
// ctrl+o や exchange_dir は、つないだままの形と、分けた形の両方で引ける。
// 関数は VitePress が文字にしてブラウザに渡すので、外の変数を使わずに書く。

/** 索引を作るときの区切り方。 */
export function tokenize(text) {
  const out = []
  for (const [run] of text.normalize('NFKC').toLowerCase().matchAll(/[a-z0-9]+(?:[+._:-][a-z0-9]+)*|[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}ー々]+|[@!?]/gu)) {
    if (/^[a-z0-9@!?]/.test(run)) {
      out.push(run)
      const parts = run.split(/[+._:-]/)
      if (parts.length > 1) out.push(...parts.filter((p) => p.length > 1))
    } else {
      const chars = [...run]
      if (chars.length === 1) out.push(run)
      for (let i = 0; i + 1 < chars.length; i++) out.push(chars[i] + chars[i + 1])
    }
  }
  return out
}

/**
 * 探す言葉の区切り方。つないだ英数字は、分けずにそのまま探す。
 * 日本語は、続けて打っても当たるように (「期日変更」「期日を変えたい」)、語に分けてから 2 文字ずつにする。
 * 語がいくつもあるときは、ひらがなだけの語 (を・たい) を捨て、送りがなを除く (変え → 変 で、変更にも当たる。逆に「変更」も 変 にして、「変える」に当てる)。
 */
export function tokenizeQuery(text) {
  const words = []
  const runs = []
  for (const [run] of text.normalize('NFKC').toLowerCase().matchAll(/[a-z0-9]+(?:[+._:-][a-z0-9]+)*|[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}ー々]+|[@!?]/gu)) {
    runs.push(run)
    if (/^[a-z0-9@!?]/.test(run) || typeof Intl.Segmenter !== 'function') words.push(run)
    else for (const { segment } of new Intl.Segmenter('ja', { granularity: 'word' }).segment(run)) words.push(segment)
  }
  const strong = words.filter((w) => !/^[\p{Script=Hiragana}ー]+$/u.test(w))
  const use = strong.length ? strong : runs
  const out = []
  for (const word of use) {
    const chars = [...(use.length > 1 && strong.length ? word.replace(/^変更$|\p{Script=Hiragana}+$/u, (m) => (m === '変更' ? '変' : '')) : word)]
    if (/^[a-z0-9@!?]/.test(word) || chars.length === 1) out.push(chars.join(''))
    else for (let i = 0; i + 1 < chars.length; i++) out.push(chars[i] + chars[i + 1])
  }
  return out
}

export const searchOptions = {
  detailedView: true,
  miniSearch: {
    options: { tokenize, processTerm: (term) => term },
    searchOptions: {
      tokenize: tokenizeQuery,
      processTerm: (term) => term,
      combineWith: 'AND',
      fuzzy: false,
      // 打っている途中の英単語と、日本語の 1 文字だけを、前の部分で当てる。
      prefix: (term) => /^[a-z]{2}/.test(term) || [...term].length === 1,
      boost: { title: 6, titles: 2, text: 1 },
      // ページの題に当たったものと「やりたいことから探す」を先に。早見表・前のキー・instructions の全文は、くわしいページの後に。
      boostDocument: (id, term, stored) =>
        (stored?.titles?.length ? 1 : 1.6) * (/\/howto#/.test(id) ? 2 : 1) * (/\/(?:keys|tui\/classic|mcp\/instructions)(?:#|$)/.test(id) ? 0.6 : 1),
    },
  },
  translations: {
    button: { buttonText: '検索', buttonAriaLabel: '使い方を検索' },
    modal: {
      displayDetails: '本文も出す',
      resetButtonTitle: '消す',
      backButtonTitle: '検索を閉じる',
      noResultsText: '見つかりませんでした:',
      footer: {
        selectText: '開く',
        selectKeyAriaLabel: 'enter',
        navigateText: '選ぶ',
        navigateUpKeyAriaLabel: '上',
        navigateDownKeyAriaLabel: '下',
        closeText: '閉じる',
        closeKeyAriaLabel: 'esc',
      },
    },
  },
}
