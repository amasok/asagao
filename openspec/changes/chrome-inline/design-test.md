# 設計: テスト (段 1・2・4)

段 3 は `design-write.md` 6 章。

`internal/chromesetup/exttest/` (Node、`npm run -s ext:test`)。Asana の HTML を写した小さな作り物を `exttest/asana.mjs` に置く。クラスと入れ子だけを写し、名前や番号は架空にする。今の作り物の DOM (`fakes.mjs`) で足りない分 (`MutationObserver`・`getClientRects`・子の結合子) だけを足し、依存は増やさない。時計は `mock.timers` で進める (ADR 0014)。

- **置く**: 4 つの開き方 (右のペイン・全画面・ボード・受信トレイ) で、`.TaskPane-feed` の直前にちょうど 1 つ。サイドバー・一覧も。
- **置き直す**: `.TaskPaneBody` を差し替えると新しいほうに 1 つ。明暗の切り替え。5 回で諦め、`href` が変わるとまた試す。
- **諦める**: 2.1 の目印を**1 つずつ**外した全部の組で、何も足されず、ページのほかの要素が 1 つも変わらない。目印が 2 つあるとき。拡張が消えたとき (`runtime.id` なし)。
- **境目**: content script に届いた全部の知らせを集め、作り物の名前・文・書き手がどこにも出ない。送り手の違う `read`・`size`・`placed`・`hide` (content script・Asana でないタブ・`frameId` 0・ほかの拡張) を断る。URL を言う `read` を送っても、タブの URL の中身しか返らない。
- **競争**: 読んでいる間に URL が変わる・隠す・設定を切る。どれも前の中身が出ない。
- **悪い文字**: `views` の今のテストと同じ文字を、枠の画面にも。
- 数の上限 (31 回目、たくさんの枠で受け口は 1 回)。
- Go: manifest の値、`inline.js` に無いもの、`commitref` の受信トレイの形と似て非なる形、段 2 の `of`、版 1 と 2 の答え。

実機 (段ごと): 9 章の表と、カンプとの照合。
