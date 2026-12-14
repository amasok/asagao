# エージェントの書き込みを承認待ちに積み、人が承認したものだけを送る (Issue #246)

振る舞いを足す変更。スキーマの移行が 1 つある (承認の表 `approvals` と、outbox の 3 列)。

## なぜ

- エージェントを権限の確認を切ったサンドボックス (Docker Sandboxes) で動かし、asagao はホストで動かして MCP で渡している。`dry_run` → `confirm` の札は、エージェントだけで通せる (札は「人が確かめた」証ではない)。
- `require_confirm` が守るのはカスタムフィールドとコメントだけで、`completed`・`due_on` などは札なしで送られる。
- 「人の目を通った書き込みだけが外に出る」を、エージェントの振る舞いでなく asagao の作りで守りたい。作りは yugao (ADR 0100・0112) の承認にそろえる: 内容の指紋、ホストだけが持つ鍵 (`approval.key`) での HMAC 署名、送る直前の確かめ直し。

## 何を変えるか

- **設定**: `[write] approval = "off" | "required"` (既定 `off`)。`asagao mcp --require-approval` でも有効にできる (引数では切れない)。設定が読めない・他人が書ける設定ファイルなら `required` として動く。
- **積む** (design.md 3 章): `required` のとき、エージェントの入口 (`mcp:*`・`cli:agent`) と、名乗りによらず CLI のすべての書き込みのうち、Asana と GitHub に送るものを、outbox に `awaiting_approval` の状態で積む。push・sync は送らない。1 回の呼び出しを 1 つの承認 (`apv_…`) にまとめる。手元だけのデータ (`desk:`) と TUI は今のまま。outbox を通らずに直に書く道 (`asagao api` の書き込み、プロジェクトの作成・テンプレート・複製・アーカイブ・メンバー) と、エージェントの入口の outbox の道具 (`resolve_outbox`・`outbox retry` ほか) は断る。エージェントの呼び出しは、人の未送信の行やほかの承認の行を変えられない。
- **承認する** (design.md 4 章・design-tui.md): TUI の承認待ちの画面で、全文 (タスク名と gid・欄ごとの before / after・コメントの全文・書き手) を見て `a` で承認、`d` で捨てる。承認は指紋を記録し、`$XDG_CONFIG_HOME/asagao/approval.key` で署名して、その場で送る。
- **送る** (design-send.md): 送る直前に署名・指紋・取り消しの一覧・Asana の今の値 (承認した before と同じか) を確かめ、合わなければ送らずに `held` (理由つき)。送った後に読み直して after と比べ、違えば `done` に `mismatch: true` を付ける (再送しない)。
- **読む** (design-read.md): `asagao approval list|show [--json]`、MCP の `list_approvals`・`get_approval` (`--read-only` でも出す)。承認・却下の道具は MCP にも CLI にも置かない。MCP の書き込みの応答に `awaiting_approval`・`approval_id`・`fingerprint` を足す。

## 変えないこと

- `approval = "off"` (既定) では、今の書き込み・送り・テストがそのまま通る。
- TUI の書き込みは承認を通らない (人の入口)。
- 確認札 (`require_confirm`) は今のまま。承認待ちとは別のもので、札を付けても承認待ちは飛ばせない。

## やらないこと

- asagao web と passkey の承認 (#247)。承認の記録 (`approved_by` に `user:web` を入れられる) と一覧の形 (`web_path`) は、#247 でそのまま使える形にしておくだけ。
- コメントの末尾の 1 行 (#248)。指紋は #248 が付けた後の全文 (積んだ payload) で作る。
- TUI の書き込みへの署名 (design-send.md 4 章の 2)。
