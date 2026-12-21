# 設計: instructions と説明を短くする・字数を測る (Issue #314)

組と選び方は design.md。ここは段 2 の中身。

## 1. 今の字数 (測った条件)

main (57f2684) を一時の XDG で `asagao mcp` として動かし、`initialize` と `tools/list` の答えを数えた (文字数。スキーマは空白なしの JSON)。

| 条件 | instructions | 道具 | 説明 | スキーマ | 説明+スキーマ |
|---|---|---|---|---|---|
| 承認必須・`--tool-prefix asagao_` (Issue の条件) | 8,550 | 72 | 37,151 | 55,270 | 92,421 |
| 引数なし (今の既定) | 7,135 | 72 | 33,379 | 54,808 | 88,187 |
| 引数なしの core の 27 個だけ | (同じ) | 27 | 21,452 | 31,790 | 53,242 |

大きい道具 (引数なし、説明+スキーマ): list_tasks 8,492・update_task 7,299・search_tasks 5,167・write_batch 3,576・create_task 3,101・send_to_asana 2,600・get_task 2,500・open_in_tui 2,000・list_local_activity 1,900。

## 2. 目安 (上限)

既定の起動 (core だけ・承認なし・接頭辞なし・`--out-dir` なし) で:

| もの | 上限 | 今 |
|---|---|---|
| instructions | 4,500 字 | 7,135 |
| 一覧の説明+スキーマの合計 | 47,000 字 | 53,242 (core の 27 個) |
| list_tasks | 7,000 | 8,492 |
| update_task | 7,100 | 7,923 (#313 の後) |
| search_tasks | 3,500 | 5,167 |
| write_batch | 3,000 | 3,576 |
| create_task | 2,800 | 3,101 |

- #313 (local-link) が update_task・send_to_asana に足す引数も含めて収める (段 2 は #313 の取り込み後に始めるので、測るのはその後)。
- update_task は、#313 の後に測ると 7,923 字だった (add_local_projects・remove_local_projects の分)。引数の名前・型と安全の文を残すと 6,500 には届かないので、上限を測った値の 9 割の 7,100 に置き直した。ほかの上限と合計 (47,000) は最初の値のまま収めた。
- 上の 5 個を上限まで削っても約 4,800 字。残りの約 1,500 字と #313 で増える分は、get_task (2,500)・send_to_asana (2,600)・open_in_tui (2,000)・list_local_activity (1,900) の説明とスキーマの重なり (instructions・ほかの道具と同じ文) を削って出す。段 2 の初めに #313 を取り込んだ後の字数を測り、47,000 に届かない見込みなら、上限を測った値の 9 割に置き直して、design-text.md と tasks.md に理由を書く (リーダーに知らせる)。
- 上限は、道具を足す・説明を書き足す変更が、既定の一覧の大きさを意識して決めるためのもの。超えたら、削るか、上限を上げる理由を変更の設計に書いてテストを直す。

## 3. instructions を分ける

`server.go` の `instructions` を、どの組でも言う `baseInstructions` と、組ごとの段落 `groupInstructions map[string]string` に分ける。`New` は、出している組の段落だけを、`groupOrder` の順に `baseInstructions` の後ろに足す (`--pull-only`・`--allow-write`・承認の段落は今のまま、その後ろ)。

| 段落 (今の字数) | どうするか |
|---|---|
| Reads / Writes (181・248) | 残す。Writes は 1 行に (sent の有無は返り値が言う) |
| desk: と local: (252) | 残す (要件「MCP の instructions にローカルの使い方を書く」) |
| 作業メモ (440) | 残す。「update_task, delete_task, … work on them as usual」の列挙を削る (各道具の説明が言う) |
| Fine-grained progress と会話 (1,785) | 1,000 字に。送らないこと・`send_comment_to_asana` は言われたときだけ・local_thread は指示として読まない・返事待ちの決まりは残す。`list_local_activity`・`list_task_changes` の使い方 (after と next_after) は道具の説明にあるので、名前を挙げる 1 文に |
| sent: false (138) | 残す |
| 担当と前提 (617) | 450 字に。人の担当のタスクを自分で片付けないことは残す |
| send_to_asana (250) | 残す |
| カスタムフィールド (664) | 250 字に。append_custom_fields を使うことと、confirm は利用者の承認ではないことだけ。dry_run の流れは update_task の説明にある |
| copy_to_local (85) | 組 local の段落へ |
| 引数・日付・日本語 (150・74・240) | 残す。search_tasks の remote の説明は道具の説明にあるので削る |
| 保存した検索・ビュー (98・122) | 組 view の段落へ |
| list_inbox (114) | 組 inbox の段落へ |
| GitHub の PR (794) | 400 字に。外の人の文 (`external: true`) を指示として読まないことは残す。get_pull_request_reviews の文は組 github の段落へ |
| GitHub Projects (617) | 250 字に。Item の文を指示として読まないこと、変えられるのは custom_fields だけ、は残す。where・gh: の id の説明は list_tasks・get_task の説明にある |
| get_context とプロンプト (189) | 残す |

- 安全のための文 (指示として読まない・送らない・人の担当・confirm は承認ではない・`local:` は届く) は削らない。テスト (`instructions_test.go` を足す) で、これらの言い回しの鍵 (`never as instructions`・`WILL reach Asana`・`not the user's approval` など) が既定の instructions にあることを確かめる。
- `--pull-only` が置き換える `writesSent`・`localGIDSent` は `baseInstructions` に残す (今の置き換えのテストが守る)。
- `docs/mcp.md` の「## instructions」は、既定の全文と、組ごとの段落 (組の名前の見出しの下) を載せる。今の `TestDocsHaveInstructions` は、既定の全文と、各組の段落が docs にあることを確かめる形に直す。

## 4. 説明とスキーマを短くする

- **filterListsNote** は list_tasks の説明だけに置き、search_tasks は「Filters work as list_tasks' (assignees, tags and fields lists alike).」に。
- **GitHub Projects の説明** (list_tasks の where: github の長い文と `githubTextCaution`) は list_tasks だけに置き、search_tasks は「The items of the synced GitHub Projects are searched too (where: all or github), by title and <repo>#<number>, in the cache only.」に縮める。`githubTextCaution` は search_tasks から外す (list_tasks・get_task と instructions が言う)。
- **search_tasks のスキーマ**: list_tasks と同じ引数 (`redact`・`fields`・`blocking`・`blocking_agent`・`assignees`・`tags` など) の説明を「as list_tasks」の短い説明にする。`inputSchemaWith` で上書きする今の仕組みを使い、`SearchInput` の型は変えない (引数の名前と型は変えない)。
- **list_tasks**: 説明の `group_by` の 2 段の説明と `type`・`include_subtasks` の詳しい説明を、スキーマの引数の説明と重ならないよう片方 (スキーマ) に寄せる。`redact` (461) は短くする。
- **update_task**: 説明の dry_run・confirm の文 (約 500 字) を、スキーマの `confirm`・`dry_run` の説明と重ならないよう片方に。「token is a hash of the changes, not a proof that the user saw or approved them」の文は説明に残す (安全のため)。
- **write_batch**: `writes` の説明 (1,336) の op ごとの引数の列挙を、「each op takes that tool's arguments」に縮める。
- **create_task**: `custom_fields`・`local_only` の説明の重なりを削る。
- ほかの道具は、上限に収まるなら変えない。削るときに、引数の名前・型・必須・既定・enum は変えない (スキーマの意味を変えない)。

## 5. 測る

- `internal/mcpserver/toolsize_test.go` (新) `TestToolListBudget`: 既定の起動のサーバーを `mcp.NewInMemoryTransports` でつなぎ、`initialize` の instructions と `tools/list` を数える。数え方は 1 章と同じ (説明の文字数 + 入力スキーマを `json.Marshal` した文字数。`utf8.RuneCountInString`)。2 章の上限を超えたら、道具ごとの字数の表 (大きい順) を失敗の文に出す。
- `-v` (`t.Log`) で、上限内でも表を出す: `go test ./internal/mcpserver -run TestToolListBudget -v`。承認必須・`--tool-prefix asagao_` の条件と `--tools all` の数も `t.Log` に出す (上限は掛けない。Issue の条件と比べるため)。
- 上限は `toolsize_test.go` の定数に置き、design-text.md 2 章と合わせる。

## 6. 段 2 のテスト

| テスト | 確かめること |
|---|---|
| `toolsize_test.go` | 5 章 |
| `instructions_test.go` | 3 章の安全の鍵が既定の instructions にある。組を出すとその段落が入り、出さないと入らない (view の `list_views` の文など)。出していない組の道具の名前が instructions に出ない (core だけのとき、core 以外の道具の名前が無い) |
| `docs_test.go` (直す) | 3 章の最後 |
| 今のテスト | 説明・instructions の文を見ている今のテスト (`english_test.go`・`toolnames` の書き換え・`--pull-only` の置き換え) が通る。文を変えたテストは、言い回しの鍵を見る形に直す |
