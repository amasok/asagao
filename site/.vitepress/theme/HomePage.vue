<script setup>
import { withBase } from 'vitepress'

const doors = [
  {
    name: 'TUI',
    lead: 'キーボードで、タスクを見る・変える',
    command: 'asagao',
    link: '/tui/',
    more: [
      ['画面の構成', '/tui/screen'],
      ['キー操作', '/tui/keys'],
      ['待っているもの', '/tui/today'],
    ],
  },
  {
    name: 'コマンド (CLI)',
    lead: 'スクリプトから使う。JSON でも出せる',
    command: 'asagao task list',
    link: '/cli/',
    more: [
      ['見る・探す', '/cli/find'],
      ['変える', '/cli/edit'],
      ['git 連携', '/cli/git'],
    ],
  },
  {
    name: 'AI エージェント',
    lead: 'Claude Code などから、MCP で読み書きする',
    command: 'claude mcp add asana -- asagao mcp',
    link: '/agents/',
    more: [
      ['MCP サーバー', '/mcp/'],
      ['タスクについて聞く', '/agents/ask'],
      ['承認してから送る', '/agents/approval'],
    ],
  },
  {
    name: 'Chrome の拡張',
    lead: 'Asana の横に、ローカルのメモと返事待ちを出す',
    command: 'asagao chrome install',
    link: '/chrome/',
    more: [
      ['見えるもの', '/chrome/#見えるもの'],
      ['つながらないとき', '/chrome/help'],
    ],
  },
]

const keys = [
  ['a', '足す'],
  ['s', '変える'],
  ['x', '済みにする'],
  ['f', '絞る'],
  ['@', 'エージェントに頼む'],
  ['!', '待っているもの'],
  ['space', 'ほかの操作'],
  ['?', 'ヘルプ'],
]

const popular = [
  ['一覧で見る・タスクを足す', '/tui/list'],
  ['詳細（項目・コメント・PR）', '/tui/detail'],
  ['絞り込み', '/tui/filter'],
  ['ボード', '/tui/board'],
  ['まとめて操作', '/tui/bulk'],
  ['承認待ち', '/tui/approval'],
  ['未送信の変更・競合', '/tui/outbox'],
  ['ローカルだけのタスク', '/local/'],
  ['オフライン編集', '/sync/offline'],
  ['GitHub につなぐ', '/github/'],
  ['見た目とキーの設定', '/tui/config'],
  ['困ったとき', '/help'],
]

function search() {
  document.querySelector('#local-search button')?.click()
}
</script>

<template>
  <div class="front">
    <header class="front-head">
      <h1>asagao の使い方</h1>
      <p>
        asagao は、ターミナルで Asana を扱う道具です。Asana のデータをこのパソコンに写しておくので、一覧も検索も速く、オフラインでも直せます。
      </p>
      <button type="button" class="front-search" @click="search">
        <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><circle cx="11" cy="11" r="7" /><path d="m20 20-4-4" /></svg>
        <span>使い方を検索</span>
        <small>期日、承認、ctrl+o など</small>
      </button>
      <ul class="front-ways">
        <li><a :href="withBase('/start')"><b>はじめる</b><span>インストールから最初の同期まで</span></a></li>
        <li><a :href="withBase('/howto')"><b>やりたいことから探す</b><span>したいことと、使うキーやコマンド</span></a></li>
        <li><a :href="withBase('/keys')"><b>キーの早見表</b><span>画面ごとのキーを 1 ページで</span></a></li>
      </ul>
    </header>

    <figure class="home-shot">
      <img :src="withBase('/images/tui.png')" width="1600" height="900" alt="asagao の TUI。左にプロジェクト、真ん中にタスクの一覧、右に選んだタスクの詳細が並ぶ" />
      <figcaption>TUI の画面。プロジェクト・タスク・人名は架空のものです。</figcaption>
    </figure>

    <section aria-labelledby="first-keys">
      <h2 id="first-keys">まず覚えるキー</h2>
      <ul class="front-keys">
        <li v-for="[key, name] in keys" :key="key"><kbd>{{ key }}</kbd>{{ name }}</li>
      </ul>
    </section>

    <section aria-labelledby="doors">
      <h2 id="doors">入り口から探す</h2>
      <div class="front-doors">
        <article v-for="d in doors" :key="d.name">
          <h3><a :href="withBase(d.link)">{{ d.name }}</a></h3>
          <p>{{ d.lead }}</p>
          <code>{{ d.command }}</code>
          <ul>
            <li v-for="[text, link] in d.more" :key="link"><a :href="withBase(link)">{{ text }}</a></li>
          </ul>
        </article>
      </div>
    </section>

    <section aria-labelledby="popular">
      <h2 id="popular">よく見るページ</h2>
      <ul class="front-list">
        <li v-for="[text, link] in popular" :key="link"><a :href="withBase(link)">{{ text }}</a></li>
      </ul>
    </section>
  </div>
</template>
