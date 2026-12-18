## ADDED Requirements

### Requirement: web の一覧を名前で絞る
asagao web の一覧は、`/` (全部) のほかに `/n/<名前>` (名前は英数字と `-`・`_`・`.` の 1〜64 文字) で開け、その名前の承認だけを出さなければならない (MUST)。絞っているときは、絞っている名前・見えている数・隠れた件の数・名前の選び・「全部を見る」を一覧の上に出す。絞りを変えると選んだものを外す。`/api/approvals` の項目は `name` を持ち、名前はページに文字として (HTML としてでなく) 入れる。承認の画面 (`/a/<id>`) の見出しにも名前を出し、戻る先は来た一覧。`asagao web open --approval-name <名前>` は `/n/<名前>` を開く一度きりの URL を作り、承認の ID と一緒には使えない (終了コード 1)。名前は絞りの目印だけで、passkey の承認の確かめは変わらない。
根拠: Issue #303 (design.md 6.3・7 章)

#### Scenario: 名前で絞った一覧を開く
- **WHEN** `prj-a` の承認 2 件とほかに 3 件がある状態で `asagao web open --approval-name prj-a` を動かす
- **THEN** ブラウザに `/n/prj-a` の一覧が開き、2 件だけが並び、「ほかに 3 件」と「全部を見る」が出る

#### Scenario: 形の違う名前のパス
- **WHEN** `asagao web open --approval-name '<script>'` を動かす
- **THEN** 終了コード 1 で終わり、URL は作られない

#### Scenario: 絞りを変えると選んだものが外れる
- **WHEN** `/` の一覧で 2 件を選び、名前の選びで `prj-a` に変える
- **THEN** 選んだものは無くなる
