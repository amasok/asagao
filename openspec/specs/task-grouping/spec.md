# task-grouping Specification

## Purpose

タスクの一覧を 2 段までの基準でグループ分けする決まり (Issue #241)。TUI での選び方、入れ子の見出しとたたみ方、ボード・カレンダーでの扱い、記憶した分け方の互換を書く。今の実装は `internal/app/grouping.go`、`internal/tui/grouping.go`、`internal/tui/collapse.go`。

## Requirements

### Requirement: グループ分けは 2 段まで、同じ基準は 1 回
Asana のプロジェクトのタスクは、1 段目 (親) と 2 段目 (子) の 2 段まで基準を選んで分けられる (MUST)。基準はセクション・単一選択で読み取り専用でないカスタムフィールド・担当者で、同じ基準を 2 回は選べない。ローカルのプロジェクトはセクションだけ、GitHub の Project は 1 段だけとする。
根拠: internal/app/grouping.go (Groupings・ParseGroupings・StoredGroupings); TestParseGroupings, TestStoredGroupings

#### Scenario: 担当者の中を優先度で分ける
- **WHEN** 担当者を 1 段目、単一選択のフィールド「優先度」を 2 段目に選ぶ
- **THEN** 担当者ごとのグループの中に、その担当者のタスクだけで作った優先度のグループが並ぶ

#### Scenario: 同じ基準を 2 回指定する
- **WHEN** CLI で `--group-by assignee,assignee` を指定する
- **THEN** 同じ基準は 1 回だけ、というエラーになり、何も出力しない

### Requirement: TUI で 2 段を選ぶ
TUI の `|` は、1 段目の一覧で選んだ後に 2 段目の一覧を出す (MUST)。2 段目の一覧の先頭は「分けない」で、1 段目に選んだ基準を含まない。2 段目で `enter` を押したときに、プロジェクトごとに記憶する。2 段目で `esc` を押すと何も変えない。ローカルのプロジェクトと GitHub の Project では 2 段目の一覧を出さない。
根拠: internal/tui/grouping.go (showGroupByPicker・setGroupBy); TestGroupByPickerTwoSteps

#### Scenario: 2 段目で「分けない」を選ぶ
- **WHEN** 2 段で分けているプロジェクトで `|` を押し、1 段目に担当者、2 段目に「分けない」を選ぶ
- **THEN** 担当者だけの 1 段で分かれ、状況の行は「分け方: 担当者」になる

### Requirement: 入れ子の見出しと、たたみ方
2 段のとき、リストとタイムラインは親の見出しの下に子の見出しを字下げして並べ、子はタスクのあるものだけを出す (MUST)。親の見出しはカーソルが止まる行になる。`-` はカーソルのタスクの子のグループをたたみ、見出しの上ならその見出しのグループをたたむ・開く。`_` は開いた親の下に開いた子があれば子を全部、なければ親を全部たたむ。開いた直後や選んでいたタスクが消えたときのカーソルは、見出しよりタスクの行を先にとる。`+` は全部開く。たたんだ子は `<親のキー>|<子のキー>` で記憶する。1 段のときの見た目とキーの動きは変えない。
根拠: internal/tui/data.go; internal/tui/collapse.go (visibleRows・toggleGroup・setAllGroups); TestNestedGroupRows, TestCollapseNested

#### Scenario: `_` を 2 回押す
- **WHEN** 担当者 › 優先度で分けたリストで、何もたたんでいない状態から `_` を 2 回押す
- **THEN** 1 回目で優先度の見出しが全部たたまれて担当者ごとの目次になり、2 回目で担当者の見出しが全部たたまれる

### Requirement: ボードとカレンダーは 2 段目を使わない
2 段のとき、ボードの列は 1 段目のグループだけで作り、`H` / `L` は 1 段目の値を変える (MUST)。カレンダーは今と同じく分けない。
根拠: internal/tui/board.go (boardColumns); TestBoardUsesFirstAxis

#### Scenario: 担当者 › 優先度でボードを開く
- **WHEN** 担当者 › 優先度で分けたプロジェクトでボードに切り替える
- **THEN** 列は担当者ごとで、状況の行に「ボードは 1 段目だけ」と出る

### Requirement: 記憶した分け方の互換
TUI の記憶 (`ViewState.GroupBy`) は、1 段なら今の形のまま、2 段なら 2 つを `,` でつないだ形にする (MUST)。今までに記憶した 1 段の値はそのまま 1 段として読む。2 段のうち使えなくなった段は落として読み、記憶は書き換えない。
根拠: internal/app/grouping.go (Groupings.Stored・StoredGroupings); TestStoredGroupings

#### Scenario: 2 段目のフィールドがプロジェクトから外れた
- **WHEN** `assignee,field:<gid>` を記憶したプロジェクトから、そのフィールドが外れる
- **THEN** 担当者だけの 1 段で分かれ、記憶は `assignee,field:<gid>` のまま残る
