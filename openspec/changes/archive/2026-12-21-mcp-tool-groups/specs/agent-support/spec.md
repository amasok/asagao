## ADDED Requirements

### Requirement: MCP の道具を組に分けて既定では core だけを出す
MCP サーバーのすべての道具は、ちょうど 1 つの組 (core・project・local・template・time・tag・view・agent_chat・inbox・attachment・comment_edit・github・outbox・goal) に入らなければならない (MUST)。組の表は `internal/mcpserver` の 1 か所に置き、登録した道具が表に無ければテストが失敗する。`asagao mcp` は、`--tools` (くり返しても `,` でつないでもよい) か config.toml の `[mcp] tools` に書いた組と道具だけを一覧に出す (`--allow-write` に書いた書き込みの道具は組によらず足す)。`--tools` があれば設定は使わない。どちらも無ければ core の組だけを出す。`all` はすべての組。知らない名前・空の値・`--tool-prefix` の付いた名前・無くした道具の名前では起動しない (終了コード 1)。
根拠: 実装で書く (design.md 1・2 章)

#### Scenario: 何も書かずに起動する
- **WHEN** `--tools` も `[mcp] tools` も無く `asagao mcp` を起動し、クライアントが `tools/list` を呼ぶ
- **THEN** 一覧は core の 27 個だけで、save_view や list_time_entries は無い

#### Scenario: フラグが設定に勝つ
- **WHEN** config.toml に `[mcp] tools = ["all"]` があり、`asagao mcp --tools core,time` で起動する
- **THEN** 一覧は core と time の道具だけになる

#### Scenario: 組の名前を間違える
- **WHEN** `asagao mcp --tools core,tme` を動かす
- **THEN** 終了コード 1 で、知らない名前と組の一覧を出し、サーバーは起動しない

#### Scenario: 道具を足して組を決めない
- **WHEN** 新しい道具を登録し、組の表に書かない
- **THEN** テストが失敗する

### Requirement: 出していない道具を呼ばれたら断る
MCP サーバーは、登録したうえで組で出していない道具を名前で呼ばれたら、何もせずに断らなければならない (MUST)。`--pull-only`・承認必須・`--allow-write` の断りが当たる呼び出しは、今の断りを先に返す。組の断りは道具のエラー (`tool_not_listed`) で、その道具の組と、利用者に `--tools` か `[mcp] tools` で足してもらえることを言い、エージェントが自分で設定を変えないよう書く。Asana・GitHub に書く道具なら書き込みの記録に断った行を書く。`write_batch` の中の書き込み (set_parent など) は組で断らない (許可は `--allow-write` が決める)。`--allow-write` に書いた書き込みの道具は、組によらず一覧に出す。
根拠: 実装で書く (design.md 3 章)

#### Scenario: 出していない書き込みの道具を呼ぶ
- **WHEN** `--tools core` のサーバーで、エージェントが save_view を名前で呼ぶ
- **THEN** 道具のエラーで組 "view" と足し方が返り、views.toml は変わらない

#### Scenario: 許可した道具は組によらず出る
- **WHEN** `asagao mcp --allow-write save_view` を `--tools` なしで起動する
- **THEN** 一覧に save_view が出て呼べ、list_views は出ない

#### Scenario: まとめた道具を呼ぶ
- **WHEN** エージェントが get_project_brief を呼ぶ
- **THEN** 道具のエラーで、get_project の `brief` を読むよう案内される

### Requirement: 承認必須のサーバーはどの引数でも断る道具を出さない
書き込みが承認必須で起動した MCP サーバーは、承認必須ではどの引数でも断られる道具 (resolve_outbox・create_task_from_template・create_project_from_template・duplicate_project) を、`--tools all` でも一覧に出してはならない (MUST NOT)。名前で呼ばれたら、今と同じ承認の断りを、ハンドラを呼ばずに返す (`--pull-only` と重なる道具は、今どおり `pull_only` の断りを先に返す)。
根拠: 実装で書く (design.md 4 章)

#### Scenario: 承認必須で全部の組を出す
- **WHEN** `ASAGAO_REQUIRE_APPROVAL=1` で `asagao mcp --tools all` を起動し、`tools/list` を呼ぶ
- **THEN** 一覧に resolve_outbox と duplicate_project が無く、create_project は有る

### Requirement: 既定の道具の一覧と instructions の大きさに上限を置く
既定の起動 (core だけ・承認なし・接頭辞なし) の instructions は 4,500 字以下、一覧の説明と入力スキーマの合計は 47,000 字以下でなければならない (MUST)。テストで数え、超えたら道具ごとの字数を出して失敗する。instructions は、どの組でも言う部分と組ごとの段落に分け、出している組の段落だけを言う。外の文を指示として読まないこと・`local:` の gid は Asana に届くこと・confirm は利用者の承認ではないことは、既定の instructions から削らない。
根拠: 実装で書く (design-text.md 2〜5 章)

#### Scenario: 説明を書き足して上限を超える
- **WHEN** core の道具の説明を書き足して、既定の一覧の合計が 47,000 字を超える
- **THEN** テストが失敗し、道具ごとの字数の表が出る

#### Scenario: 組の段落
- **WHEN** `--tools core` で起動する
- **THEN** instructions に list_views や list_inbox の文が無い

## MODIFIED Requirements

### Requirement: MCP の文書とサーバーをずらさない
docs/mcp.md は、MCP サーバーが登録するすべてのツール (ReadOnly とプランと組で隠れるものも含む) の名前と、既定の instructions の全文と組ごとの段落を載せる (MUST)。テストで、`--tools all` で登録したツールの名前がすべて docs/mcp.md に出ること、組の表が `internal/mcpserver` の組の表と等しいこと、既定の instructions の全文と組ごとの段落が docs/mcp.md にあることを確かめる。docs/mcp.md には、ローカルのタスクの節 (`desk:` と `local:` の違い、返り値、作り先、使えないツール) と、`asagao hook allow-local-only` を使う許可の設定を置く。
根拠: 実装で書く

#### Scenario: ツールを足して文書を忘れる
- **WHEN** 新しいツールを登録し、docs/mcp.md の表に足さない
- **THEN** テストが失敗する

#### Scenario: 組を変えて文書を忘れる
- **WHEN** 組の表の道具を別の組に移し、docs/mcp.md の組の表を直さない
- **THEN** テストが失敗する
