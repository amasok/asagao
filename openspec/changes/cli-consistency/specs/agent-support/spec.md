## ADDED Requirements

### Requirement: --json のときのエラーを JSON で出す
CLI に `--json` を付けたとき、エラーは標準エラーに 1 つの JSON `{"error": "...", "hint": "..."}` で出し、終了コードは 1 にする (MUST)。`error` は `--json` なしのときの `error: ` のあとの文と同じ中身、`hint` は使い方の誤りと `--yes` が要るエラーのときだけ付ける。標準出力には、それまでに出した結果の JSON 以外を出さない。フラグの解析で止まったときも、`--` より前に `--json` があれば JSON で出す。値の制御文字はエスケープする。`--json` なしのエラーは今のテキストのまま。
根拠: 実装で書く (design.md 4 章)

#### Scenario: --yes が要るエラー
- **WHEN** `asagao task rm <gid> --json` を `--yes` なしで実行する
- **THEN** 標準出力は空で、標準エラーに `error` と `hint` の JSON が出て、終了コードは 1

#### Scenario: 結果を出したあとのエラー
- **WHEN** `--json` の書き込みが結果の JSON を標準出力に出したあとでエラーで終わる
- **THEN** 標準出力の JSON は 1 つのままで、エラーの JSON は標準エラーに出る

#### Scenario: --json なし
- **WHEN** `asagao task rm <gid>` を `--yes` なしで実行する
- **THEN** 標準エラーに今と同じ `error: …` の文が出る
