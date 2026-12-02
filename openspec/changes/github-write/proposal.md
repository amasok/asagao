# GitHub Projects (v2) の Item を asagao から書き換え、手元のタスクを GitHub に送る (Issue #106)

振る舞いを足す変更。GitHub に初めて書き込む。スキーマの移行を 2 つ足す (今の末尾 29 番の次の 30・31 番。取り込む順番はリーダーが決める)。下敷きは #104 (github-pr-review)・#105 (github-projects) の読み取りの土台と、#110 (place-providers) の設計の 1 章・2 章 (outbox の置き場所の列・置き場所ごとのロック・手元の送る記録を `item_links` に移す・「送る」を「どこからどこへ」に)。

## なぜ

#105 で GitHub Projects の Item を asagao で読めるようになったが、Status を 1 つ変えるにもブラウザで GitHub を開くしかない。手元 (#99) で書いた作業メモを GitHub の Project に載せるときも、人が写している。agent も Project の Item を読めるのに、進み具合 (Status) を自分で動かせない。

## 何を変えるか

段に分ける (design.md 1 章)。この変更で承認を求めるのは段 1〜3。Issue の残り (Asana のタスクから Issue を作る・Issue を閉じる / 開き直す・担当とラベル・コメント・下書きを Issue にする) は段 4 として別の Issue にする (「決めること」の 2)。

- **段 1: Item のフィールドを変える** (Status を含む。単一選択・Iteration・日付・数値・テキスト、値を消す)
  - TUI: 詳細のフィールドの行で `enter`、ボードの `H` / `L` (列を移すと値が変わる)、リストの `m`、まとめて操作の `space $` (#100)。
  - CLI: `task field gh:PVTI_… Status "In Progress"` (`--clear`)。
  - MCP: `update_task` の `custom_fields` に Project のフィールドの名前と値。
  - outbox に置き場所の列 (`place`) を足し、GitHub の操作 `github.set_field` を積む。オフラインでも積み、同期のときに送る。送る前に GitHub の今の値を読み、積んだときの値から変わっていれば `[競合]` にする。
  - 送るのは `<db>.push.github.lock` の中で 1 本ずつ。secondary rate limit の内側に収める (1 秒の間隔・1 分の上限・上限に当たったら休む。design.md 6 章)。
- **段 2: 手元の送る記録を `item_links` に移す** (移行 31。使い勝手は変わらない)。#110 の設計 1 章のとおり。移行の前の写し (#123) は入っている。
- **段 3: 手元のタスクを GitHub に送る**
  - TUI の `u` の行き先に GitHub の Project を足す。CLI `task send desk:… --github-project amasok/1 [--issue-repo amasok/asagao] [--status Todo]`。MCP は新しいツール `send_to_github` (先に `dry_run` で確認札を受け取り、それを付けたときだけ送る)。
  - 下書きか Issue (設定 `repos` のリポジトリ) として作り、Project に入れる。2 回送っても 1 つだけ作る。
  - 送れたか分からないときは、本文の末尾の見えない印 (`<!-- asagao:send:… -->`) で GitHub を探して照合する。利用者には聞かない。
- **agent から書くときの守り**: 書き手は入り口が決め (引数で変えられない)、書けるのはキャッシュにある Item・フィールド・選択肢だけ (GitHub の node id を引数から送らない)。1 つの MCP サーバーで 1 時間にフィールド 60 回・送る 10 回まで。`asagao hook allow-local-only` は GitHub への書き込みを許可しない。
- **書く権限**: classic PAT は `project` (Issue を作るなら `repo` か `public_repo`)、fine-grained は「Projects: Read and write」「Issues: Read and write」。足りなければ GitHub の送信を止めて案内する (`gh auth refresh -s project`)。Project ごとに `viewerCanUpdate` を取り、変えられない Project では書き換えのキーを出さない。
- **Asana と混ざらない**: Asana の送信・照合・初期化は `place = 'asana'` の行だけ、GitHub の送信は `place = 'github'` の行だけに触る (テストと archtest で確かめる)。
- **文書**: docs/github.md (書き込み・権限・上限)・docs/tui.md・docs/cli.md・docs/mcp.md・docs/local.md (GitHub に送る)・docs/sync.md。

詳しくは design.md。13 章に、ユーザーに決めてもらう点がある。

## やらないこと

- 段 4 (Asana のタスクから Issue を作る・Issue の状態・担当・ラベル・コメント・下書きを Issue にする)。別の Issue で設計する。
- PR のレビューへの返事・マージ (Issue のとおり)。
- Project のフィールドや選択肢・Iteration を作る・変えること、Item の並びを変える・アーカイブする・Project から外すこと、ほかの Issue を Project に足すこと。
- 設定に無い Project・キャッシュに無い Item への書き込み。
- GitHub Enterprise Server (api.github.com だけ。#104 と同じ)。
