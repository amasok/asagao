## ADDED Requirements

### Requirement: 追記の区切りを送るときも守る
追記の `set_custom_field` は、足す文字列ごとの区切り (`append_seps`: 空白か改行) を持ち、送る直前に Asana の値に足し直すときも、畳み込むときも、その区切りを使う (MUST)。区切りを持たない payload (今までに積んだもの) は空白として送る。
根拠: 実装で書く (design.md 3.3)

#### Scenario: 改行区切りの追記を足し直す
- **WHEN** 手元の「PR」が `A` のときに改行区切りで `B` を追記し、送る前に偽 Asana の「PR」が `A\nC` になっている
- **THEN** 偽 Asana に `A\nC\nB` が PUT される

#### Scenario: 区切りを持たない payload
- **WHEN** `append_seps` の無い追記の操作を送る
- **THEN** 今までどおり空白で区切って足す

#### Scenario: 区切りの違う 2 つの追記を畳み込む
- **WHEN** オフラインで「PR」に空白区切りで `B`、続けて改行区切りで `C` を追記する
- **THEN** 1 つの操作になり、送るときに Asana の値に `B` を空白で、`C` を改行で、この順に足す
