## ADDED Requirements

### Requirement: MCP の open_in_tui
MCP の道具 `open_in_tui` は、`task`・`project`・`view` か `approval` (と任意の `name` か `to_pid`) を、`asagao open` と同じ検査と選び方 (`name` があればその名前の TUI だけ) (フォルダの鍵は MCP のサーバーのフォルダ) で動いている TUI に渡さなければならない (MUST)。書き手は `mcp:<名前>` で渡し、TUI は画面を移さずに届けるだけにする。答えは `asagao open --json` と同じ形で、TUI が動いていないとき・`name` の TUI が無いときもエラーにせず、ほかの TUI には届けずに `delivered: false`・`reason: "not_running"` を返す。断られたとき (`refused`)・答えないとき (`not_answering`) と分ける。
根拠: 実装で書く (design.md 4 章)

#### Scenario: 届けるだけ
- **WHEN** 書きかけの無い TUI が動いている状態で、エージェントが `open_in_tui` に `task` を渡す
- **THEN** 答えは `delivered: true`・`state: "held"` で、TUI の画面は移らず、利用者が `ctrl+o` を押すと移る

#### Scenario: TUI が無い
- **WHEN** TUI が動いていない状態で `open_in_tui` を呼ぶ
- **THEN** 道具のエラーにならず、`delivered: false`・`reason: "not_running"` が返る

#### Scenario: 名前の TUI が無い
- **WHEN** `prj-billing` の TUI だけが動いている状態で、エージェントが `open_in_tui` に `name: "prj-security"` と `task` を渡す
- **THEN** `delivered: false`・`reason: "not_running"` が返り、`prj-billing` の TUI には何も届かない
