## ADDED Requirements

### Requirement: --json のときのエラーを JSON で出す
CLI に `--json` を付けたとき、エラーは標準エラーの最後の行に 1 行の JSON `{"error": "...", "hint": "..."}` で出し (前に注意の行が出ることはある)、終了コードは 1 にする (MUST)。`error` は `--json` なしのときの `error: ` のあとの文と同じ中身、`hint` は知らないコマンド・フラグの誤り・`--yes` が要るエラーのときだけ付ける。標準出力には、それまでに出した結果の JSON 以外を出さない。フラグの解析で止まったときも、`--` より前に真の `--json` があれば JSON で出す (`--json=false` は数えない)。値の制御文字はエスケープする。`--json` なしのエラーは今のテキストのまま。
根拠: 実装で書く (design.md 4 章)

#### Scenario: --yes が要るエラー
- **WHEN** `asagao task rm <gid> --json` を `--yes` なしで実行する
- **THEN** 標準出力は空で、標準エラーの最後の行に `error` と `hint` の JSON が出て、終了コードは 1

#### Scenario: 結果を出したあとのエラー
- **WHEN** `--json` の書き込みが結果の JSON を標準出力に出したあとでエラーで終わる
- **THEN** 標準出力の JSON は 1 つのままで、エラーの JSON は標準エラーに出る

#### Scenario: --json なし
- **WHEN** `asagao task rm <gid>` を `--yes` なしで実行する
- **THEN** 標準エラーに今と同じ `error: …` の文が出る
