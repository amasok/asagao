# 設計 (分冊): 確認札を必須にする (#189)

design.md の 4 章。言葉と方針は design.md の冒頭と 0 章。

## 4. 札を必須にする (#189)

### 4.1 有効にする方法

```toml
# config.toml
[write]
require_confirm = true
```

- 設定の値は、CLI のすべての書き込みと、`asagao mcp` の両方が読む (書き込みのたびに読み直す。`[local] agent_send` と同じ)。
- `asagao mcp --require-confirm` は、その MCP サーバーだけを必須にする。設定が `false` でも有効。設定が `true` なら、引数なしでも有効 (引数で外すことはできない)。
- MCP を `--require-confirm` 付きで登録しても、CLI には効かない (別のプロセス)。docs/setup.md・docs/agents.md に「エージェントに Bash を許しているなら、設定のほうを使う」と書く。
- 環境変数では有効にしない。エージェントが自分の環境を選べるため。
- 設定が読めない (壊れている) ときは、必須として扱う (断る側に倒す)。読む関数は `AgentSend` と同じ `func() (bool, error)`。

### 4.2 何を断るか

必須が有効なとき、次の書き込みは、札のない呼び出しを断る。札が違う・空なら、今の「札が違う」の断り。

| 入り口 | 対象 | 断る形 |
|---|---|---|
| MCP `update_task` | Asana のタスクの `custom_fields`・`append_custom_fields` | 札なし。ほかの引数と一緒 (分けて呼ぶよう言う) |
| MCP `add_comment`・`update_comment`・`delete_comment` | Asana のタスク・コメント | 札なし |
| CLI `task field` (設定・追記・`--clear`・`--add-option`) | Asana のタスク | `--confirm` なし |
| CLI `comment add`・`edit`・`delete` | Asana のタスク・コメント | `--confirm` なし |

- `dry_run`・`--dry-run` はいつでも使える (何も書かない)。CLI の `--dry-run` は写しのストアの上で本当に書くので、写しの上では必須を外す (`dryRunStore` で組み立てるとき `RequireConfirm` を渡さない)。
- 項目に送っていない変更があると札が出ない (`unsent`、Issue #165 のまま)。必須のときはオフラインで続けて書けないので、断りの文と docs に「同期してから」と書く。
- **対象にしないもの**: 手元だけ (`desk:`) のタスク・コメント (Asana に送らない)、GitHub の Item の項目 (`dry_run` を持たず、送る前に GitHub の値で決める今の仕様のまま)、TUI。
- 断るのは書く前 (何も書かず、何も積まない)。`update_task` で項目とほかの引数を一緒に渡したときは、ほかの引数も書かない。

### 4.3 断りの文

MCP (英語の文。MCP の今のエラーと同じく `worded` の MCP 向けの言い方で、英語だけ):

```
confirm is required (this asagao requires a confirm token for custom fields and comments):
call with dry_run: true first, show the user what it returns, then call again with the same arguments and its confirm
```

`update_task` でほかの引数と一緒のとき: `… custom_fields and append_custom_fields need their own call: make the other changes in another call, then dry_run the fields`。

CLI:

```
$ asagao task field 1209000000000001 PR --append https://github.com/o/r/pull/2
error: 確認札が要る設定です（[write] require_confirm）。先に --dry-run で前と後と札を出し、同じ引数に --confirm <札> を付けて実行してください
```

### 4.4 知らせ方

- MCP: 必須のとき、instructions に 1 段落を足す ("This server requires a confirm token for …: always dry_run first and show the user the result")。`update_task`・コメントの 3 つの説明にも「必須のときは札が要る」を足す (起動の時点で決まるので、説明の文を組み替える。`ReadOnly` と同じやり方)。説明は起動したときの値で、動いている間に設定を変えると食い違うが、断りの文がそれだけで分かるようにする。
- CLI: `agent-guide` に、設定が有効なら `--dry-run` から始めることを書く。断りの文が設定の名前を言うので、エージェントは最初の断りで気づける。
- 承認の証ではないことは、今の文 ("The token is a hash of the changes, not a proof that the user saw or approved them") をそのまま使い、必須の段落にも同じ文を置く。

### 4.5 守れないこと

必須は手すりで、守りの境目ではない。

- エージェントは `dry_run` してすぐ札を付けて書ける。利用者に見せたかは asagao には分からない。見せることを強いるのは Claude Code の許可の確認 (札付きの呼び出しで止まる) の仕事。
- 設定ファイルの場所は `XDG_CONFIG_HOME`・`HOME` で決まり、無ければ既定の値で動く。エージェントは `XDG_CONFIG_HOME=/nonexistent asagao comment add …` のように、ファイルを書かずに必須を外せる (今の `[local] agent_send` も同じ)。印を store.db にも置いても、新しい `XDG_DATA_HOME` と keychain のトークンで別の store を作れば外せるので、asagao の中だけでは閉じられない (9 章の 5)。docs に「環境変数で外せる。守りの境目は Claude Code の許可の確認」とはっきり書く。
- MCP の登録が作業フォルダの `.mcp.json` にあると、エージェントは `--require-confirm` を消せる (起動し直したときに効く)。docs に、利用者の設定 (`claude mcp add -s user`) に登録するよう書く。
- 対象外の書き込みは、必須でも書ける: 名前・説明などの変更、`git scan` のコメント (本文はエージェントが選べるコミットメッセージ)、手元だけのタスクに札なしで書いた項目の手元の値とコメントを `send_to_asana` (`include_comments`・`with_subtask_fields`) で上げること (9 章の 6)。docs と `--help` に対象の一覧を書き、「これ以外は対象外」と明記する。対象を広げるのは別の Issue にする (許可リスト #188 とあわせて考える)。

