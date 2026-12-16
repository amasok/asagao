# 書ける MCP でも「取り込むだけ」の sync を選べるようにする (Issue #272)

振る舞いを足す変更と、1 つの不具合の修正。SQLite のスキーマの移行はない。

## なぜ

- `--read-only` なしの MCP の `sync` は、未送信の変更を送ってから取り込む。利用者が TUI・CLI で積んだ変更 (オフラインで直した分・送るのに失敗して残った分) も送られる。
- `--read-only` にすれば送らないが、ローカルのタスク・ローカルの会話も書けなくなる。「最新を読む」「利用者の未送信を送らない」「ローカルを書ける」の 3 つを同時に満たす登録が無い (Issue #272 の表)。
- MCP の案内は「最新が要るなら先に `sync`」と勧めるので、エージェントは自然に `sync` を呼ぶ。今はエージェントへの指示 (「`sync` を呼ばない」) で凌いでおり、作りの上の守りが無い。
- 読んだところ、`--read-only` の `sync` でも、GitHub の未送信 (`github.set_field`・`github.create_*`) は送っている (`ghsync` の `pushInSync` が `SyncOptions.PullOnly` を見ない)。docs/mcp.md の「`--read-only` では取り込むだけ」と合わない。

## 何を変えるか

- **段 1: `sync` の引数と CLI** (design.md 1・2 章)
  - MCP の `sync` に引数 `pull_only` (既定 `false`) を足す。`true` なら取り込むだけで、Asana・GitHub の未送信は送らない。
  - CLI の `asagao sync` に `--pull-only` を足す (TUI・CLI・MCP をそろえる)。
  - 取り込むだけのときは、送らずに残った件数を `result.push.remaining` (GitHub は `providers[].push.remaining`) に入れ、`note` (CLI は 1 行) で知らせる。
  - 取り込むだけの同期 (`--read-only` の MCP を含む) は、GitHub の未送信も送らない (不具合の修正)。
- **段 2: 起動の引数 `asagao mcp --pull-only`** (design.md 3 章)
  - サーバー全体で何も送らない。`sync` は `pull_only` にかかわらず取り込むだけ。Asana・GitHub への書き込みは outbox に積むだけで、送るのは利用者の TUI・CLI の同期。
  - 書いたらすぐ Asana・GitHub に書く道具 (積まずに書くもの) は一覧に出さず、名前で呼ばれたら断る。
  - `--allow-write` と一緒に使える (例: ローカルの道具だけを許し、送らない)。`--read-only` とは一緒に使えない。
  - instructions・`sync` の説明・書き込みの返事の `note` を、送らないサーバーの形にする。

## 変えないこと

- `sync` の既定 (引数なし) の振る舞い: 送ってから取り込む。
- `--read-only` の振る舞い (GitHub の未送信を送らなくなる修正のほか)。
- `--allow-write` の値の形。`--allow-write sync` は今と同じくエラー (文言は、取り込むだけの形があることを足す)。
- TUI の同期 (利用者が自分で送るので、取り込むだけの形は足さない)。

## 変わること (注意)

- **`--read-only` の MCP の `sync` と、取り込むだけの同期は、GitHub の Item の欄の変更・下書きの作成を送らなくなる。** 今まで `--read-only` の `sync` で送られていたものは、TUI か `asagao sync` で送られる。

## やらないこと

- `--allow-write` の値で取り込みと送りを分けること (例 `sync:pull`)。`--allow-write` を付けない (全部許す) 登録で使えないため (design.md 5 章)。
- 書いた直後の送りを、その書き込みの分だけに絞ること (今は未送信をすべて送る)。`--pull-only` で送らない形は作るが、「自分の分だけ送る」形は作らない。
- 承認 (`--require-approval`) の流れを変えること。
