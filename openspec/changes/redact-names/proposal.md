# タスクの JSON から人の名前を伏せる (Issue #169)

振る舞いを足す変更。スキーマの移行はない。

## なぜ

タスクの要約をメモや共有の場に置くとき、担当者などの人の名前を後から手で消す手間がある。出す側で、人の名前を役割の言葉に置き換えた JSON を選べるようにする。

## 何を変えるか

- CLI の `task list`・`task search`・`task show` に `--redact` を足す。JSON (`--json`・`--output`) のときだけ使え、JSON でない出力と一緒なら断る。
- MCP の `list_tasks`・`search_tasks`・`get_task` に `redact` (真偽) を足す。`out` で書き出すときも同じ中身になる。
- 伏せるのは、人を表すフィールドだけ (下の表)。名前は役割の言葉に置き換え、人の gid は空にする。自分 (同期で分かった自分の gid と同じ人) は「自分」にする。説明・コメントの本文、タスクの名前には触らない。
- 置き換えは `internal/readmodel` の 1 か所 (`TaskSummary`・`TaskDetail` などを書き換える関数) にまとめ、CLI と MCP の両方がそれを呼ぶ。

| フィールド | 置き換え |
|---|---|
| `assignee` (行・サブタスク) | `{gid: "", name: "自分" か "担当者"}` |
| `followers` | 各人を `{gid: "", name: "自分" か "フォロワー"}` |
| `stories[].created_by`・MCP の `comments[].author` | 「自分」か「書いた人」(gid は空。MCP の `mine` はそのまま) |
| コメントでない活動 (`stories` の `type` が `comment` でないもの) の `text`・`html_text` | 空にする (Asana が人の名前を入れて作る文のため) |
| `people` のカスタムフィールド | `value` を空 (null)、`display` を「N 人」 |
| GitHub の Item の `author`・`assignees`・`comments[].author` | 「作成者」「担当者」「書いた人」 |
| PR の `author`・`reviews[].author`・`requested[].login` | 「作成者」「レビュアー」「レビュアー」(`requested` のチームの名前は残す) |

## 決めた点

- **gid も外す。** 共有の場に置く目的では、gid から人をたどれてしまうため。どの人かの区別 (同じ人が 2 か所に出ること) も残らない。区別の付く仮名 (担当者 1・2) は、今回は作らない。
- **`group_by: "assignee"` (CLI は `--group-by assignee`) と一緒には使えない** (グループの名前が人の名前になるため)。断る。
- **TUI は見送る。** TUI にはファイルへの書き出しがない (#170 で入った書き出しは CLI と MCP だけ)。
- 手元のタスクの `created_by`・`changed_by` (`tui`・`mcp:<名前>` などの書き手の種類) は人の名前ではないので残す。

## やらないこと

- 本文 (説明・コメント・GitHub の本文) の中の名前やメンションを消すこと。
- 設定ファイルでの既定化。テキストの出力の伏せ字。`list_users`・`list_inbox`・プロジェクトの道具など、タスクの一覧・詳細でない道具の `redact`。
