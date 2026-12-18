## ADDED Requirements

### Requirement: MCP の open_in_tui
MCP の道具 `open_in_tui` は、`task`・`project`・`view` か `approval` (と任意の `name` か `to_pid`) を、`asagao open` と同じ検査と選び方 (`name` があればその名前の TUI だけ) (フォルダの鍵は MCP のサーバーのフォルダ) で動いている TUI に渡さなければならない (MUST)。書き手は `mcp:<名前>` で渡し、TUI は画面を移さずに届けるだけにする。答えは `asagao open --json` と同じ形で、TUI が動いていないときもエラーにせず `delivered: false`・`reason: "not_running"` を返す。データを書かないので、`--read-only`・`--pull-only`・`--allow-write` に左右されない。
根拠: 実装で書く (design.md 4 章)

#### Scenario: 届けるだけ
- **WHEN** 書きかけの無い TUI が動いている状態で、エージェントが `open_in_tui` に `task` を渡す
- **THEN** 答えは `delivered: true`・`state: "held"` で、TUI の画面は移らず、利用者が `ctrl+o` を押すと移る

#### Scenario: TUI が無い
- **WHEN** TUI が動いていない状態で `open_in_tui` を呼ぶ
- **THEN** 道具のエラーにならず、`delivered: false`・`reason: "not_running"` が返る
