## ADDED Requirements

### Requirement: 断られてローカルに戻したものの答え
上げる作成が断られてローカルに戻したタスクは、一緒に上げたサブタスクも下に足したサブタスクも、作成 1 件につき 1 つ、理由 `rejected` で捨てた変更に記録する (MUST)。CLI の書き込みのあとの文と MCP の `note` は、これを「Asana で削除された」と言わず、ローカルに戻したと答え、`sent` は `false` にする。
根拠: Issue #472; app/pushnow.go (Returned); cli/report.go (pushText); mcpserver/server.go (pushReport); TestPushNowReturnedIsNotDeleted, TestWriteUnderARefusedTask, TestCreateUnderARefusedTask

#### Scenario: サブタスクを作ったら親が断られた
- **WHEN** MCP の `create_task` で上げている途中のタスクの下にサブタスクを作り、その push で親の作成が 400 で断られる
- **THEN** 答えは `sent: false` で、`discarded` に親とサブタスクの作成が `reason: "rejected"` で入り、`note` はローカルに戻したと述べる

### Requirement: 付け直しの要るものを分けて知らせる
作成を断られたタスクに付けていてローカルに置けないものは、削除とも取りやめとも別の見出しで、付いていないので付け直すよう知らせる (MUST)。TUI の 1 行の知らせは、ほかの件数のうち付け直しの要る件数も出す。MCP の `note` も件数を分ける。
根拠: Issue #472; readmodel/discard.go (NotKept); ui/format/format.go (DiscardGroup); tui/write.go (discardStatus); readmodel/sendonly.go (DiscardOf); TestDiscardNotKeptLine, TestDiscardStatusCountsWhatIsNotKept, TestSendOnlyRejectedSaysWhatCameBack

#### Scenario: 作れなかったタスクの添付
- **WHEN** ローカルのタスクを上げる作成が 400 で断られ、その下のサブタスクに付けた添付を取りやめる
- **THEN** 付け直しの見出しの下に理由付きで出し、全文の欄にファイルの場所を出す。「消えたものはありません」とは言わない

### Requirement: 作れなかったタスクの移動は取りやめとして知らせる
作成を断られたタスクの下に作ったタスクの未送信の移動は、取り消して捨てた変更に記録し、取りやめの見出しの下に理由付きで出す (MUST)。
根拠: Issue #472; readmodel/discard.go (DiscardReasonMovedNotMade); TestRefusedTreeUndoesTheMoves

#### Scenario: 下のサブタスクを並べ替えていた
- **WHEN** 上げている途中のタスクの下に作った 2 つのサブタスクの片方を、もう片方の下へ移し、親の作成が 400 で断られる
- **THEN** 2 つとも作った場所でローカルに戻り、移動は取りやめの見出しの下に出る

## MODIFIED Requirements

### Requirement: 取りやめた変更は削除と分けて理由付きで知らせる
取りやめたもの (マイルストーンへの変更・開始日・カスタムタイプ、削除、作成を断られた親への移動) は、「Asana で削除されたもの」とは別の見出しで知らせ、行に理由を出す (MUST, #285)。`outbox discarded` の文の出力と MCP の note でも、削除と分ける。見分けは、payload が開始日だけ、または種類とカスタムタイプだけの `update_task`・`update_project` か、`delete_task` で、理由がコードでも削除の文でもないこと。`set_parent` は、移した先の親か、動かしたタスク自身を作れなかった理由のものだけ。
根拠: readmodel/discard.go (Withdrawn、DeletedInAsana); ui/format/format.go (DiscardGroup、DiscardLine); mcpserver/server.go; TestDiscardWithdrawnHeadingAndReason, TestDiscardWithdrawnExcludes

#### Scenario: マイルストーンへの変更を取りやめた
- **WHEN** Asana でタスクに開始日が付いていたので、push がマイルストーンへの変更を送らずに取りやめる
- **THEN** sync のあとの知らせは取りやめの見出しの下に出し、行のかっこに理由を出す。「Asana で削除されたもの」の見出しには出さない

#### Scenario: 移した先のタスクを Asana が受け付けない
- **WHEN** 送信待ちのローカルのタスクの下へ Asana のタスクを移し、そのあと親の作成が 400 で断られる
- **THEN** 移したタスクは元の場所に戻り、その `set_parent` も捨てた変更に記録して、取りやめの見出しの下に理由付きで出す (TestRejectedSendTellsTheMovesUnderIt)
