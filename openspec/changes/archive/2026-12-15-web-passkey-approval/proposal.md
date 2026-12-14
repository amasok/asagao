# ブラウザで passkey (Touch ID) を使って承認する: `asagao web` (Issue #247)

振る舞いを足す変更。スキーマの移行は無い (#246 の `approvals`・outbox の列をそのまま使う)。#246 (agent-write-approval) の段 2a・2b・3 が main に入ってから実装する。

## なぜ

- ふだんはブラウザのダッシュボードで作業の状況を見ている。承認のたびに端末の TUI に移るのは手間で、承認待ちを溜めがち。
- ダッシュボードのコードはエージェントが書き換えられる。ダッシュボードのボタンは承認の証にできない。承認の画面と本人確認は asagao に組み込んだものにする。
- yugao は `yugao web` (ADR 0112) で同じことができる。両方を同じ手順 (一覧 → 承認の画面 → Touch ID 1 回) で承認したい。

## 何を変えるか

- **設定**: `[web_approval] enabled = true` (既定は無効)。設定ファイルが読めない・他人が書けるなら無効。
- **鍵の登録** (design.md 3 章): TUI の承認待ちの段 (`!` の中) の `P` で passkey の画面を開き、`a` で登録する。登録の手順・割り込みと自動操作の検出は yugao と同じ。公開鍵は `$XDG_CONFIG_HOME/asagao/web-credentials.json` (0600、`approval.key` の HMAC つき)。消すのも TUI だけ。
- **起動** (design.md 1 章): `asagao web [--print-url]`。`127.0.0.1` と `::1` だけで待ち、ポートは毎回 OS が選ぶ。15 分なにもしなければ止まる。無効のとき・鍵が無いときは何も待ち受けずに終了コード 2。
- **承認** (design.md 4 章): 一覧から選び、選んだ承認の指紋をすべて混ぜたチャレンジに、UV つきで 1 回だけ署名させる。承認の前に中身を作り直して比べ、変わったものは外す。記録の書き手は `user:web`。記録・署名・送る前の確かめは #246 のまま。
- **守り** (design-web.md 3 章): 一度きりのトークン → Cookie (`HttpOnly`・`SameSite=Strict`)、状態を変える要求は `POST` だけで CSRF トークン・`Origin` の完全一致・`Content-Type: application/json`、`Host` の完全一致、CORS ヘッダーを出さない、画面は組み込みだけ・CSP。
- **直リンク** (design-web.md 4 章): `asagao web open [<approval_id>] [--print-url]`。動いている web があれば、同じ利用者だけが開ける UNIX ソケットで新しい一度きりのトークンを頼み、`/a/<approval_id>?t=<トークン>` を開く (無ければ裏で起動してから)。`--print-url` は URL を 1 行出すだけ (60 秒・一度きり)。
- **一覧の `web_path`**: `approval list --json`・MCP の `list_approvals` の各項目に `/a/<approval_id>` を出す (承認できる状態のものだけ)。

## 変えないこと

- `[web_approval]` が無効 (既定) なら、今の TUI・CLI・MCP の振る舞いはそのまま。
- 承認の記録 (`approvals`・outbox の `approved`・`signature`)、指紋と署名の文、送る前後の確かめ、`held` は #246 のまま。web は `approved_by = 'user:web'` を書くだけ。
- MCP と CLI のエージェントの入口に、承認・却下・鍵の登録と削除の道は作らない。

## やらないこと

- web から捨てる (`Discard`)・outbox の行の解決。TUI だけ。
- 別のマシン・別の端末からの承認 (待ち受けの先を広げる設定は作らない)。
- Windows での `asagao web` (UNIX ソケットと権限の確かめが要るため。起動すると断る)。
- WebAuthn の結果を残す新しい表。振り返りは書き込みの記録 (audit) に 1 行足すだけ。
