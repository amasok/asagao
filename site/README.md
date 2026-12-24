# 使い方サイト

<https://amasok.github.io/asagao/> の元です。VitePress で作り、`.github/workflows/pages.yml` が GitHub Pages に出します。

**文を直すのは `docs/*.md` です。** ここは `docs/` を読んでページに分けるだけで、写しは持ちません (`src/` は生成物で、コミットしません)。

## 動かす

Node 22 以上が要ります。

```sh
cd site
npm ci --ignore-scripts
npm run dev      # http://localhost:5173/asagao/ (docs/ を直したら、もう一度動かす)
npm run build    # 作って、リンク・見出し・本文の抜けを確かめる
npm test         # 部品のテスト
```

## はじめて出すとき

リポジトリの Settings → Pages で、Source を「GitHub Actions」にしておきます。していないと、deploy が失敗します。

## 分け方を直す (`pages.mjs`)

`groups` が、左の一覧とページの分け方の表です。1 行が 1 ページで、`take` に `docs/` の見出しをそのまま書きます。書き方は `pages.mjs` の頭にあります。

| `docs/` でしたこと | どうなるか |
|---|---|
| 見出しの下の文を直した・下の見出しを足した | 何もしなくてよい (上の見出しと同じページに入る) |
| 新しい見出し (`##` など) か文書を足した | 「そのほか」のページに出て、警告が出る。`pages.mjs` に足す |
| `take`・`holds`・`keySheet` に書いた見出しの名前を変えた・消した | ビルドが失敗する。`pages.mjs` を直す |
| 見出しへのリンクが切れた | ビルドが失敗する。`docs/` を直す (すぐ直せないときだけ `linkFixes` に書く) |

- **キーの早見表**は、`docs/tui.md` の「キー」の表から作ります。どの画面に置くかは `keySheet` です。
- **やりたいことから探す**は `content/howto.md` に手で書きます。リンクは `docs/` から見た形 (`tui.md#絞り込み`) で書くと、分けたあとのページに付け替わります。
- トップは `.vitepress/theme/HomePage.vue`、色と字は `.vitepress/theme/style.css` です。
- 依存は VitePress と、図 (Mermaid) を描くための mermaid だけです。版は固定しています。（VitePress が使う Vite 5 には、開発サーバーを外に公開したときの弱点が残っています。`npm run dev` に `--host` を付けないでください。Pages に出すのはビルドしたファイルだけなので、サイトには関係しません。）
