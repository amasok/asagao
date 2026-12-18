## ADDED Requirements

### Requirement: 外から承認待ちをレーンで絞って開く
`asagao open --approvals` は動いている TUI に承認待ちの一覧を開かせ、`--approvals-lane <レーン>` (単独でもよく、`--approvals` とみなす。`--task`・`--project`・`--view`・`--list`・`--approval` とは断る) はそのレーンで絞って開かせなければならない (MUST)。MCP の `open_in_tui` は `approvals`・`approvals_lane` で同じことをし、`approvals` で `approvals_lane` を省くと起動の `asagao mcp --lane` を使う。TUI を選ぶ `--lane`・`lane` (もとの `--name`・`name`)・`to_pid` の選び方は変えない。TUI は受けたレーンを確かめ直し、形が違えば断る。
根拠: Issue #303 (design.md 6.1・6.2 章)

#### Scenario: レーンで絞って開く
- **WHEN** レーンの無い TUI が動いている状態で `asagao open --approvals --approvals-lane prj-a` を動かす
- **THEN** TUI は承認待ちの一覧を `prj-a` に絞って開く

#### Scenario: 組み合わせの誤り
- **WHEN** `asagao open --task <gid> --lane prj-a` を動かす
- **THEN** 終了コード 1 で終わり、TUI には何も届かない

### Requirement: 外から開いた承認を絞りで隠さない
`--approval <id>` (`open_in_tui` の `approval`) の件が TUI の今の絞りで隠れるときは、件を隠したまま開いてはならず、絞りをその件のレーン (レーンなしなら `全部`) に変えて下の行で知らせる (MUST)。届けるだけのとき (書きかけ・エージェントから) は `ctrl+o` で開くときに絞りを変える。
根拠: Issue #303 (design.md 6.1 章)

#### Scenario: 絞りで隠れる件を開く
- **WHEN** `prj-a` に絞った TUI に `asagao open --approval <prj-b の承認の id>` を動かす
- **THEN** 絞りは `prj-b` に変わり、カーソルがその件に置かれ、下の行に絞りを変えたことが出る
