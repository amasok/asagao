# asagao の文書

English: [en/README.md](en/README.md) (getting started, TUI, CLI, the Chrome extension, setup, sync, local-only tasks, GitHub, other features, MCP, AI agents, troubleshooting)

同じ中身を、検索とキーの早見表の付いた[使い方サイト](https://amasok.github.io/asagao/)でも読めます。

最初の 1 回の通し方 → 入り口ごと → しくみと機能 → 困ったとき、の順に並べています。初めてなら [はじめる](getting-started.md) から読んでください。

## はじめる

- [はじめる](getting-started.md): インストール → ログイン → 最初の同期 → TUI → Claude Code に登録

## 入り口ごと

- [TUI](tui.md): 画面の構成、印と色、キー操作、前のキーとの対応、使う場面ごとの動き、クイック追加、エディタ、画像、見た目とキーの設定
- [コマンド (CLI)](cli.md): コマンドの一覧と絞り込み、git 連携、API を直接呼ぶ
- [MCP サーバー](mcp.md): ツールとプロンプト、ローカルのタスク、instructions の全文、許可の設定、添付できるフォルダ、Docker Sandboxes（sbx）
- [asagao web](web.md): AI の書き込みの承認をブラウザで passkey（Touch ID）でする、`web open`、ダッシュボードから
- [Chrome の拡張](chrome.md): Asana の横のサイドパネルで、ローカルのタスク・会話と、返事待ち・答え・承認待ちを見る。入れ方、隠す、会社の Chrome で使えないとき
- [AI エージェントから使う](agents.md): `.asana.json`、`--dry-run`、作業メモにローカルのタスクを使う、追記と確認札、人の名前を伏せる、`[agent]` に聞く、CLAUDE.md に貼るブロック

## しくみと機能

- [セットアップ](setup.md): OAuth・設定ファイル・環境変数・データの置き場所・前の版に戻す・旧名からの移行
- [同期とオフライン](sync.md): 何をいつ同期するか、オフラインの変更と競合、キャッシュにないタスクを探す
- [ローカルだけのタスク](local.md): Asana に送らないプロジェクトとタスク。仕組み、手順、データの安全
- [GitHub の PR と Project](github.md): PR のレビューの状態、PR 欄との食い違い、GitHub の Project を見る・書く
- [そのほかの機能](features.md): カスタムタイプ・タイムトラッキング・テンプレート・保存した検索

## 困ったとき

- [困ったとき](troubleshooting.md): 症状 → 原因 → どこを見るか

## 開発者向け

- [設計](design/README.md)、[要件定義](design/requirements.md)（v0.1 のころのもの）
