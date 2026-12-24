import { isScreen, keysOf, screenHtml } from '../scripts/lib.mjs'

/** 本文の描き方: キーは <kbd>、端末の画面の図は桁をそろえ、Mermaid の図は部品に、画像には大きさを付ける。 */
export function markdownRules(md, images) {
  const escape = md.utils.escapeHtml

  const code = md.renderer.rules.code_inline
  md.renderer.rules.code_inline = (tokens, idx, options, env, self) => {
    const around = tokens.map((t) => t.content).join('')
    const keys = keysOf(tokens[idx].content, env.frontmatter?.keys, around)
    if (!keys) {
      // `task create [--due]` のような長いコードは、空白のところでだけ折り返す (-- のあとで切らない)。
      return code(tokens, idx, options, env, self).replace(/>([^<]*)<\/code>/, (_, text) => {
        const words = text.split(' ').map((w) => (w.length > 1 && w.length <= 32 ? `<span class="word">${w}</span>` : w))
        return `>${words.join(' ')}</code>`
      })
    }
    return `<span class="keys" v-pre>${keys.map((k) => `<kbd>${escape(k)}</kbd>`).join(' ')}</span>`
  }

  const fence = md.renderer.rules.fence
  md.renderer.rules.fence = (tokens, idx, options, env, self) => {
    const { info, content } = tokens[idx]
    const lang = info.trim()
    if (lang === 'mermaid') return `<MermaidChart><pre v-pre>${escape(content)}</pre></MermaidChart>\n`
    if (!lang && isScreen(content)) {
      return `<div class="screen" tabindex="0" role="group" aria-label="画面の例" v-pre><pre>${screenHtml(content.replace(/\n$/, ''))}</pre></div>\n`
    }
    return fence(tokens, idx, options, env, self)
  }

  // 広い表は、表だけを横に動かせるように包む。
  md.renderer.rules.table_open = () => '<div class="table" tabindex="0"><table>\n'
  md.renderer.rules.table_close = () => '</table></div>\n'

  const image = md.renderer.rules.image
  md.renderer.rules.image = (tokens, idx, options, env, self) => {
    const size = images[tokens[idx].attrGet('src')]
    if (size) {
      tokens[idx].attrSet('width', String(size[0]))
      tokens[idx].attrSet('height', String(size[1]))
    }
    return image(tokens, idx, options, env, self)
  }
}
