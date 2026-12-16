# 設計: 書ける MCP でも「取り込むだけ」の sync を選べるようにする (Issue #272)

## 0. 今の作り

- `readmodel.SyncOptions.PullOnly` はもうある。`internal/sync` の `Run` は `PullOnly` なら outbox を送らず (前も、取り込みの後の `catchUp` も)、`res.Push.Remaining` に Asana の未送信の数を入れる (`sync.go` 133・286 行あたり)。
- `app.Remote.RestrictToPull` (`remote.go` 172 行) は `--read-only` の MCP だけが呼ぶ。`Sync` で `o.PullOnly = true` にし (381 行)、`Writer`・`ProjectAPI`・`remotePort.writable` は `ErrPullOnly` を返す。
- **穴**: `Remote.Sync` は同じ `o` を GitHub の `providerConn.sync` に渡すが、`ghsync.Provider.sync` の `pushInSync` は `o.PullOnly` を見ずに GitHub の outbox を送る。また `o.PullOnly = true` は Asana につながったときだけ立つ。`--read-only` の `sync` でも GitHub の未送信は送られる。
- MCP の `sync` (`server.go` 253 行) は `SyncOptions{ForceFull: in.Full}` だけを渡す。CLI の `asagao sync` (`cli/sync.go`) は `--full` だけ。

## 1. 段 1: MCP の `sync` の引数 `pull_only`

```json
{"name": "sync", "arguments": {"pull_only": true}}
```

- `SyncInput` に `PullOnly bool \`json:"pull_only,omitempty"\`` を足す。説明: 「Only pull: queued local changes (also those the user made in the TUI or the CLI) are not sent and stay queued.」
- `s.sync` は `SyncOptions{ForceFull: in.Full, PullOnly: in.PullOnly}` を渡す。
- `sync` の説明 (`syncDesc`) に 1 文足す: 「pull_only=true only pulls: queued local changes, also the user's, are left for the user to send.」 `--read-only` (と段 2 の `--pull-only`) のサーバーでは、今の「This server is read-only: ...」の文のまま (引数は出すが意味が無いと書く: 「pull_only has no effect: this server never sends.」)。
- `sync` は書き込みの道具ではないので、`--allow-write` の扱いは変えない (許さなくても使える)。

### 1.1 返事

取り込むだけのときは、送らずに残った数を返し、`note` で知らせる。

```json
{
  "result": {"push": {"sent": 0, "remaining": 2}, "providers": [{"place": "github", "push": {"remaining": 1}}], ...},
  "status": {"pending": 3, ...},
  "note": "pull only: 3 queued changes were not sent (the TUI or `asagao sync` sends them)."
}
```

- 数は Asana の `result.push.remaining` と、GitHub の `providers[].push.remaining` の和。0 なら `note` は足さない。
- 数え方を Asana と GitHub でそろえる: Asana の `AsanaOutboxCounts` と同じく、`pending` と `sending` の行で、承認待ち (`approval_id` がある) を除いたもの (利用者の同期で送られるもの)。GitHub は今の `PendingGitHubOps` ではなく、この数え方の関数を store に足す。
- `note` の文は英語と日本語の組 (`tNoteSyncPullOnly`)。今の `addNote` でつなぐ (ほかの `note` と並ぶ)。
- `--read-only` の `sync` の返事にも同じ `note` を出す (今は数だけで、なぜ残ったかを書いていない)。

### 1.2 GitHub も送らない (穴の修正)

- `Remote.Sync`: `r.restricted()` なら、Asana につながる前に `o.PullOnly = true` にする (Asana につながらなくても GitHub に渡る `o` に立つ)。
- `ghsync.Provider.sync`: `o.PullOnly` なら `pushInSync` を前も後も呼ばない。代わりに `res.Push = &PushResult{Remaining: <未送信の GitHub の行の数>}` (`PendingGitHubOps` の長さ。`RecoverInterruptedGitHubOps`・`settleApprovals` も呼ばない: どちらも送りの前後の始末で、取り込むだけの同期では触らない)。
- 取り込み (PR・Project の Item) は今と同じ。
- 「ほかの asagao が同期中」の文 (`cli/sync.go` の "That process sends the changes not sent yet"、`tNoteSyncBusy`・`tNotePushBusy`) は、ロックを持つのが取り込むだけの同期かもしれないので、「送られないことがある。少し後にやり直す」の形にする。

## 2. 段 1: CLI の `asagao sync --pull-only`

```
$ asagao sync --pull-only
Pull only: 3 changes not sent yet were left as they are (send them with `asagao sync`)
Synced (changes): workspaces 1 / projects 4 (2 more listed only) / tasks fetched 12 / removed 0 / requests 9 (1.2s)
```

- `--pull-only` (bool) を足す。`SyncOptions.PullOnly` に渡す。`--full` と一緒に使える。
- 残りが 0 なら 1 行目は出さない。`--json` は `SyncResult` のまま (`push.remaining`)。
- 出力は今の `sync` と同じく英語だけ (#171)。
- 利用者のためのもの (エージェントが Bash で `asagao sync` を動かすのを止める守りではない。CLI に許可の仕組みは無いまま。docs/agents.md の書き方は変えない)。

## 3. 段 2: `asagao mcp --pull-only`

サーバー全体で何も送らない形。エージェントが `pull_only` を付け忘れても、利用者の未送信は送られない (作りの上の守り)。

```sh
claude mcp add -s user asana -- asagao mcp --pull-only --allow-write add_local_comment --allow-write create_task
```

### 3.1 振る舞い

| | `--read-only` | `--pull-only` | どちらも無し |
|---|---|---|---|
| 書き込みの道具 | 出さない | 出す (`--allow-write` で絞れる)。すぐ書く道具 (3.2) は出さない | 出す |
| `sync` | 取り込むだけ | 取り込むだけ | 既定は送って取り込む。`pull_only` で取り込むだけ |
| 書いた後 | — | outbox に積むだけ。送るのは利用者の TUI・CLI の同期 | すぐ送る (未送信をすべて) |
| ローカルだけの書き込み | — | 今と同じ (送るものが無い) | 今と同じ |

- 起動で `Remote.RestrictToPull()` を呼ぶ (`--read-only` と同じ印。`server.go` の `remote()` の条件を `s.ReadOnly || s.PullOnly` にする)。
- **送らない守りは app 層に置く。** 今は Asana だけが止まる (`remotePort.writable`・`Writer`・`ProjectAPI`・`direct()` が `ErrPullOnly`)。`Remote.Pusher(ctx, gid.PlaceGitHub)` も、`r.restricted()` なら `placeErr(gid.PlaceGitHub, readmodel.ErrPullOnly)` を返すようにする (段 1 の 1.2 と一緒に直す。`--read-only` には GitHub に書く道具が無いので、今は表に出ていない穴)。mcpserver の分かれ道 (3.3) は返事の文を作るためだけで、忘れても送られない。
- `--read-only` と一緒は、起動のエラー (`--allow-write` と同じ扱い。`--read-only` が `--pull-only` を含むため、どちらかだけを付けるよう書く)。`--allow-write` とは一緒に使える。`--allow-write` で 3.2 の隠す道具を名指ししたら、起動のエラー (許しても使えないため)。

### 3.2 隠す道具

決まりは「app 層で `ErrPullOnly` になる道具を隠す」。outbox に積む道具は、送る道具も含めて出し、積むだけにする。

- **隠す** (outbox を通らずに Asana に書く): `create_task_from_template`・`create_project_from_template`・`duplicate_project` (`templates.go` の `onlineSyncer`)。`send_to_asana` は、プロジェクトを送るとき (`CreateProjectUnchecked` → `direct()`) だけ断る (タスクを送るときは積むので使える。道具は出す)。
- **出す** (積むだけ): ほかの書き込みの道具すべて。`send_to_asana` (タスク)・`send_to_github`・`send_comment_to_asana`・`resolve_outbox` も、積む・outbox を直すだけで、送るのは利用者の同期。
- 隠す道具は `pullOnlyHidden` (`allow.go` の `writeTools` の隣) に並べ、一覧に出さず、名前で呼ばれたら何も書かずに断る。断った記録 (`[audit]`) の `refused` の行の `reason.code` は `pull_only` (`not_allowed` と分ける)。
- 漏れを防ぐテスト: `--pull-only` のサーバーで、一覧に出る書き込みの道具を、正しい引数で偽の Asana・GitHub に対して 1 回ずつ呼ぶ。道具ごとに「outbox の行が増えた (またはローカルだけの書き込み)」か「`ErrPullOnly` で断られた」のどちらかであることと、偽のサービスに書き込みの要求が 1 本も来ないことを確かめる (引数の誤りで手前で落ちて通る、を防ぐ)。道具を足したときもこのテストが拾う。

### 3.3 書いた後の返事

- `pushReport` (`server.go`) と GitHub の送り (`ghfields.go`・`desk_github.go`・`resolve_outbox`) は、`--pull-only` なら送りを呼ばずに返す (`awaitingPush` の分かれ道と同じ所)。`sent: false` と `note`: 「queued; this server does not send: it is sent when the user syncs (the TUI or `asagao sync`).」 分かれ道を忘れても、3.1 の守りで `ErrPullOnly` になる (送られない)。
- 承認待ち (`--require-approval`) と一緒のときは、承認待ちの返事を先にする (承認されても、送るのは利用者の同期)。

### 3.4 instructions と説明

- instructions の書き込みの段落 (「Writes ... are sent to Asana right away when online」) を、`--pull-only` では「Writes are applied to the cache and queued; this server never sends them. They reach Asana when the user syncs in the TUI or with `asagao sync`. sync only pulls.」にする。
- instructions の「A "local:…" gid … WILL reach Asana on the next sync」も、「when the user syncs」にする。
- `sync` の説明は `--read-only` と同じ文の形 (「This server does not send: ...」)。
- instructions の全文を docs/mcp.md に載せていることを確かめるテスト (agent-support の「MCP の文書とサーバーをずらさない」) に、`--pull-only` 版の文も入れる。
- `docs/mcp.md` の「`--read-only` との違い」の表に `--pull-only` の列を足し、「送ることは、全部許可と同じです」の段落に「送らせたくないときは `--pull-only` (書ける) か `--read-only`」と書く。

## 4. 文書

- `docs/mcp.md`: 道具の表の `sync` (`pull_only`)、返事の `note`、`--pull-only` (段 2)、`--read-only` の `sync` が GitHub の未送信も送らないこと。`docs/en/mcp.md` も同じコミットで。
- `docs/cli.md`・`docs/en/cli.md`: `sync [--full] [--pull-only]`。
- `docs/github.md`・`docs/en/github.md`: GitHub の未送信は、取り込むだけの同期 (`--read-only` の MCP を含む) では送らないこと (1 行)。
- `docs/agents.md`・`docs/en/agents.md` の「送らせたくないときは `--read-only`」、`docs/cli.md`・`docs/en/cli.md` の `mcp [--read-only | --allow-write …]` の行、`README.md`・`README.ja.md` の MCP の登録の例のあたり、`docs/design/write-flow.md` の表、`asagao mcp` の help (`cli/mcp.go` の "use --read-only to send nothing" と `--read-only` の説明) を、`pull_only`・`--pull-only` に合わせる。
- `internal/mcpserver` の `tErrAllowSync` の文に「取り込むだけは `sync` の `pull_only` か `--pull-only`」を足す。

## 5. 選ばなかった形

- **`--allow-write sync:pull` (Issue の案 2)**: `--allow-write` を付けない (全部許す) 登録では使えず、全部許したうえで送らせない、ができない。また `--allow-write` は「書いてよいもの」の並びで、「送らない」を混ぜると意味が 2 つになる。
- **MCP の `sync` の既定を取り込むだけにする**: 今の利用者・案内 (「書けないときは次の sync で送る」) が変わる。オフラインで積んだエージェント自身の書き込みが、いつまでも送られなくなる。
- **引数 `pull_only` だけ (段 2 なし)**: 付け忘れれば送られる。Issue の「作りの上の守りが無い」は残る。
- **書いた直後の送りを、その書き込みの分だけに絞る**: outbox は畳み込み (同じタスクの更新を 1 つにまとめる) をするので、「この呼び出しの分」を切り分けるのは大きな変更になる。やらない。

## 6. 段階

| 段 | ブランチ | 中身 |
|---|---|---|
| 1 | `sync-pull-only-1` | 1・2 章、GitHub の穴、文書の `sync` の分 |
| 2 | `sync-pull-only-2` | 3 章、文書の `--pull-only` の分 |

段 1 だけでも出せる (段 2 は利用者の確認で外せる)。

## 7. 決めたこと

- 取り込むだけのときに残った数を返す: 返す (`push.remaining` は今もある。`note` を足す)。
- `--read-only` の GitHub の未送信: この変更で送らないようにする (同じ所を直すため、別の Issue にしない)。
- `--pull-only` で隠すのは app 層で断られる道具だけ。送る道具 (`send_to_*`) は積むだけで出す (3.2)。
- 送らない守りは app 層 (`Remote`) に置き、mcpserver の分かれ道は返事の文のためだけにする (3.1)。
