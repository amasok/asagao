# 設計 (段階 1): デモのデータと GIF (Issue #171)

design.md から分けた 7 章。


## 7.1 `-article`

`scripts/demodata` に `-article` を足す。今のデータに、紹介記事の画面のためのものを足す (今のデータは変えない)。データはすべて架空 (今と同じ「サンプル株式会社」と架空の人)。

「トップのタスク」は、今のデータの `top` (gid `…4001`「トップページのデザインを確定する」) を指す。My Tasks は期限順 (`store/order.go`) で、今は期限が今日・明日のタスクが前に来るため、`-article` のときだけ `top` の期限を今日より前でない一番早い日 (今日) にし、ほかの今日のタスクを明日以降にずらして、My Tasks の先頭に来るようにする (並びは段階 1 のテストで確かめる)。

- `top` に、ほかの人 (佐藤 美咲) からの質問のコメントを足す: 「来週の公開に合わせて、画像の差し替えはいつまでに必要ですか？」
- 「送っていない手元の下書き」は、手元の会話の発言 (書き手は TUI = 自分) とする: 「実装の担当に共有しました。」。`app.Desk.AddComment` を使い、Asana には送らない。今のデータは同じ文を outbox のコメント (`seedOutbox`、送信待ち) に積んでいるので、`-article` のときは outbox のコメントを積まない (詳細に同じ文が 2 回出ないため)。`-article` なしは今と同じ。
- `screenshot.sh` は今の画像を撮るだけのまま。記事用は `scripts/demodata/try.sh -article` (新しく作る) で、架空のデータの一時フォルダで TUI を開き、人が手で撮る (`try.sh` は `-article` なしでも今のデータで開ける)。`screenshot.sh` と `try.sh` は一時フォルダを作る部分を共有する (`scripts/demodata/env.sh` を source)。

```
⌂ トップページのデザインを確定する の手元 — Asana には送りません
会話 1 件
  あなた (TUI) 10:12
  │ 実装の担当に共有しました。
```

## 7.2 README の GIF

`scripts/demodata/demo.tape` を足し、`screenshot.sh` から今のテープのあとに続けて動かして `docs/images/demo.gif` を作る。15〜25 秒、1200×680、Framerate 15、2MB 以内を目安。流れ: TUI を開く → My Tasks を上下 → タスクの詳細 → `v` でボード → クイック追加で 1 件 (送らずに `esc`) → `space` メニュー → `q`。GIF のファイルを大きくしすぎないよう、撮ったあとの大きさを `screenshot.sh` が表示する。

