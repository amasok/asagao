# 設計: ローカルのタスクの担当と前提 — 上げる (Issue #296)

design.md の 6 章 (決めること 5: おすすめのまま)。段 2 で使う。

## 6.1 担当

上げない。Asana の担当は今と同じ決め方 (行き先がマイタスクなら自分、ほかは空)。ローカルの `me`・`agent` は Asana の担当とは別のもの。送った記録 (`sent_values`) に担当は入れない。

## 6.2 前提

上げる 1 回 (`DeskSendTask` の 1 回、プロジェクトを上げる `Desk.SendProject` の 1 回全体) を 1 つの組として扱う。組は、その回で上げるタスク (本人と上げるサブタスク、プロジェクトなら中のタスク全部) の集まり。

- 両側が組の中にある辺: 待つ側の作成のあとに、待つ側の `local:` の gid に `add_dependency` を outbox に積む (`payload.dependency` は前提の `local:` の gid)。
  - 積むのは `internal/store/desk_send.go` の中 (上げる道) だけで、`dependencies.go` (`SetDependencyLocal` とその `local:` の断り) は変えない。
  - 送る側は、payload の前提の gid を `RealGID` で本物の gid に引き直してから送るので、送る側の変更は要らない。作成が先に送られる (outbox の順)。
  - 積む行は、同じ回の作成と同じキューに入る。作成が承認待ち (#246) になる回では、同じ承認に入る (承認の外で先に送られない)。
  - `DeskSendTask` の 1 回では、組を決めた同じトランザクションで積む。プロジェクトを上げる 1 回では、タスクのループのあとに、この回で両側が上がった辺の分をまとめて積む (タスクごとの `DeskSendTask` の中では、相手がまだ上がっていないので積まない)。
  - 前提の作成が断られてローカルに戻ったら、この行も一緒に捨てる (今の「上げられなかったらローカルに戻す」の道に入れる)。
- 片側だけが組の中にある辺: ローカルに残す。上げたほうは「上げた印」になり、design.md 3.3 のとおりキャッシュの完了で終わったかを決める。
  - 上げた先のプロジェクトを同期していないと、キャッシュに無いので終わっていない扱いのまま残る。TUI の詳細はその前提に「Asana で待ち (同期していないので分かりません)」と出し、`x` で外せることを添える。CLI の `task show` も同じ 1 行。
- 辺は消さない (戻ったときにそのまま元に戻る)。

## 6.3 dry_run

```json
{"tasks": [{"gid": "desk:a…", "name": "API を直す", "resource_subtype": "default_task"}],
 "assignee": "not_sent",
 "dependencies_sent": [{"task": "desk:a…", "dependency": "desk:b…"}],
 "dependencies_kept": [{"task": "desk:a…", "dependency": "desk:c…", "name": "仕様を確かめる"}]}
```

- `assignee: "not_sent"` は、上げるタスクのどれかに担当があるときだけ出す。
- プロジェクトを上げる dry_run (`cli/desk.go` の `projectSendPreview`・`mcpserver/desk.go`) も、プロジェクト全体を組として同じ 3 項目を出す。
- CLI の `printSendPreview` と TUI の上げる確認にも同じことを 1 行ずつ: 「担当 (自分 / AI) は Asana に上げません」「前提 1 件は Asana の依存にします」「前提 1 件はローカルに残します: 仕様を確かめる」。
- エージェントが上げる組に守るタスク (design.md 4.1) が入っていれば、dry_run でも同じ断りにする。
