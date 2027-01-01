# store-lifecycle (キャッシュの開き方・ロック・移行・初期化)

## Purpose

キャッシュ (SQLite の `store.db`) を開く・移行する・排他する・初期化する振る舞いの基準。TUI・CLI・MCP サーバーの複数のプロセスが同じファイルを同時に使っても壊れないこと、未送信の変更を失わないこと (送り済みの行は未送信に数えない) を書く。Chrome の拡張の受け口のように、移行も片付けもせず、今のまま (読むだけ、または同じ版にだけ書く) で開く開き方も含む。何を読んで見せるかは、それぞれの領域が持つ。コンテキストは「キャッシュ」(docs/design/context-map.md)。今の実装は `internal/store` (store.go、schema.go、lock*.go、reset*.go、termsafe_driver.go)。

## Requirements

### Requirement: 開き方
`store.Open` はフォルダを 0700、ファイルを 0600 で作り、WAL・`busy_timeout` 5000ms・外部キー有効・書き込みのトランザクションは BEGIN でロックを取る (`_txlock=immediate`) 設定で開く (MUST)。既にあるフォルダやファイルの権限は変えない。
根拠: internal/store/store.go:25-59; TestWriteTxReadThenWriteDoesNotFailAsBusy, TestConcurrentWritersFromTwoStoresDoNotFailAsBusy (#50)

#### Scenario: 2 つのプロセスが同時に書く
- **WHEN** 2 つの Store が同じファイルで同時に書き込みのトランザクションを始める
- **THEN** 片方は待ち、どちらも busy で失敗しない

### Requirement: 旧名 asana-tui のフォルダを移す
コマンドは最初に、設定・データ・キャッシュのそれぞれについて、旧名のフォルダ (`$XDG_*_HOME/asana-tui`) を新しいフォルダ (`asagao`) に移す (MUST)。新しいフォルダがなく、旧名が本当のフォルダなら `os.Rename` で移し、元の場所に新しいフォルダへの (相対の) リンクを残す。古いバイナリが動いても同じストアと outbox を使い、outbox が 2 つに分かれない。新しいフォルダがあれば、それを使い、旧名のフォルダはそのままにする。
根拠: internal/config/migrate.go; internal/cli/root.go; TestMigrateLegacyDirsMovesAndLeavesLink, TestMigrateLegacyDirsBothExist, TestCommandsMigrateLegacyDirs, TestFileStoreAfterLegacyDirMigration

#### Scenario: 旧名のフォルダだけがある
- **WHEN** `~/.local/share/asana-tui` があり、`~/.local/share/asagao` がない
- **THEN** フォルダを移し、`asana-tui` は `asagao` へのリンクになる。古いバイナリがそこに書いたものは新しいフォルダに入る

### Requirement: 旧名のフォルダを移せなくても起動する
同時に起動して移すのに負けたら (新しいフォルダができていたら)、それを使う (MUST)。旧名がファイルのときや、権限がなくて移せないときは何も消さず、注意を出して起動を続ける。旧名がほかの場所のフォルダへのリンクなら、新しい名前も同じ場所へのリンクにする。MCP サーバーは旧名のフォルダのファイルも送らない。
根拠: internal/config/migrate.go; internal/cli/mcp.go (config.OwnDirs); TestMigrateLegacyDirsConcurrent, TestMigrateLegacyDirsOldIsFile, TestMigrateLegacyDirsPermissionDenied, TestMigrateLegacyDirsOldIsLink, TestCommandsWarnWhenLegacyDirCannotMove, TestOwnDirsIncludesLegacy

#### Scenario: 2 つのプロセスが同時に起動する
- **WHEN** TUI と MCP サーバーが同時に移そうとする
- **THEN** 片方が移し、もう片方は新しいフォルダを使う。どちらも失敗しない

#### Scenario: 旧名の場所がファイル
- **WHEN** `~/.local/share/asana-tui` がファイル
- **THEN** ファイルはそのままで、注意を出してコマンドを続ける

### Requirement: 移行は末尾に足し、1 回だけ当てる
スキーマの移行は `migrations` の順に、1 つずつ別のトランザクションで当て、`PRAGMA user_version` に当てた数を記録する (MUST)。版は書き込みのロックを取ってから読み直すので、同時に開いても 1 回だけ当たる。busy のときは 5 秒の中で 20ms ごとに試し直す。今の移行は 27 個。
根拠: internal/store/schema.go; store.go:67-161; TestConcurrentOpenMigratesOnce, TestBusyAttackProcessesOpenFreshAndWrite, TestRetryBusyStaysWithinBudget, TestMigrateStoreFromBeforeInboxAndFields

#### Scenario: 同じファイルを同時に開く
- **WHEN** 新しいファイルを、いくつもの Store が同時に開く
- **THEN** 各移行は 1 回だけ当たり、どれも開ける (TestConcurrentOpenMigratesOnce は 1 つのプロセスの中の複数の Store で確かめている)

### Requirement: 送信と初期化は 1 つのプロセスだけ
outbox の送信 (push)、同期全体 (`Syncer.Run`)、初期化 (`ResetUpTo`) は、`<db>.push.lock` の排他ロック (Unix は flock、Windows は LockFileEx) を待たずに取る (MUST)。取れなければ `ErrPushBusy` (「別のプロセスが未送信の変更を送信中です」) を返す。開くことと移行には、このロックを使わない。
根拠: internal/store/lock.go:10-28; lock_unix.go; lock_windows.go; internal/sync/push.go:130-137; sync.go:168-175; store/reset.go:54-58; TestBusyAttackPushLockWithWritersInOtherProcesses, TestResetWaitsForNoPush (同じ Store の中で確かめている)

#### Scenario: 同期中に初期化する
- **WHEN** 別のプロセスが同期している間に `reset` を実行する
- **THEN** 初期化は `ErrPushBusy` で止まり、何も消さない

### Requirement: 未送信の変更があれば初期化しない
初期化は、指定した番号より新しい、届いていない操作 (`outbox.Undelivered`) があれば `ErrUnsentChanges` を返し、何も消さない (MUST)。消すときは 1 つのトランザクションで、その操作を「破棄した変更」(理由は `reset`) として記録してから、キャッシュの表を消す。バックアップ付きの初期化は、先にその操作と破棄の記録を JSON (0700 のフォルダ、fsync) に書き、書けなければ何も消さない。ローカルだけのデータ (`desk_*` の表) は消さない。TUI の初期化の確認には、ローカルのタスクが消えないことと、その件数を書く。
根拠: store/reset.go; reset_backup.go; TestResetRefusesWithUnsentChanges, TestResetDeletesOnlyConfirmedChanges, TestResetWithBackup; ローカルの部分は実装で書く

#### Scenario: 確認のあとに新しい操作が積まれた
- **WHEN** 利用者が確認したあとに、ほかのプロセスが新しい操作を積む
- **THEN** 初期化は `ErrUnsentChanges` で止まり、新しい操作は残る

#### Scenario: ローカルのタスクがある
- **WHEN** ローカルのタスクが 5 件ある store を初期化する
- **THEN** キャッシュは消え、ローカルのタスク 5 件はそのまま残る

### Requirement: 読んだ文字は端末で安全にする
store から読む文字列の列は、すべて termsafe を通して端末の制御文字を取り除く (MUST)。ドライバーを包む形で入れ、グローバルには登録しない。TEXT 列の JSON は、デコードする場所で `termsafe.Unmarshal` を使う。幅の無い文字も取り除く: U+200B・U+2060〜U+2064・U+FEFF はいつも、字形の選択子 (U+FE00〜U+FE0F は見える文字、U+E0100〜U+E01EF は漢字) は直後の 1 つのほかを、U+200C・U+200D は見える文字の間の 1 つのほかを落とす。文字参照で書いたものも同じ。
根拠: internal/domain/oneline/invisible.go; internal/store/termsafe_driver.go:18-124; store.go:44; TestStoreReadsAreTerminalSafe, TestStoreOtherTextsAreTerminalSafe

#### Scenario: タスク名にエスケープシーケンス
- **WHEN** Asana から来たタスク名に ESC の制御文字がある
- **THEN** store から読んだ名前に制御文字はない

#### Scenario: 見えない文字の並び
- **WHEN** Asana から来たタスク名に、字形の選択子がいくつも続く
- **THEN** store から読んだ名前に残る選択子は、文字の直後の 1 つまでで、絵文字と漢字の字形は変わらない

### Requirement: 大きな取り込みでもほかの書き手を待たせない
タスクの upsert は、約 500ms ごとのトランザクションに分け、間に 150ms 空ける (MUST)。
根拠: internal/store/write.go:96-145; TestUpsertTasksLetsOtherWritersIn (#55)

#### Scenario: 全件の同期中に TUI で編集する
- **WHEN** 大きな全件の同期の間に、別のプロセスがタスクを書く
- **THEN** その書き込みは busy で失敗しない

### Requirement: ゴールとポートフォリオのキャッシュの片付け
ワークスペースが消えたときは、そのゴール・支えているものの一覧・期間・取得時刻の記録を消し、自分のポートフォリオでなくなったものは、自分のポートフォリオに (入れ子でも) 入っていなければ中身ごと消す (MUST)。初期化 (reset) ではすべて消す。ゴールの指標と期間は JSON の列に置き、読むときに termsafe を通す。
根拠: internal/store/goals.go; internal/store/write.go (PruneWorkspaces); internal/store/reset.go; TestGoalsGoWithTheirWorkspaceAndReset, TestPortfoliosPrune, TestGoalsAreTermsafe

#### Scenario: 入れ子のポートフォリオ
- **WHEN** 自分のポートフォリオ A の中のポートフォリオ N の、さらに中のポートフォリオ NN を開いたあと、ポートフォリオの一覧を取り直す
- **THEN** A が自分のものである間は NN も残り、A が一覧から消えると N と NN も消える

### Requirement: ローカルの表に触ってよい場所
`desk_` を含む SQL の文字列は、`internal/store` のローカルを扱うファイル (`desk*.go`)・移行 (`schema.go`)・付け替えと戻すときの呼び出し口だけに置く (MUST)。`desk_` を含む `REPLACE` と `DROP` は移行の外では書かない。`internal/sync` はローカルの store の関数を呼ばない。archtest でこれを確かめ、表の名前を組み立てる SQL を見落とさないよう、同期と初期化の後にローカルの行が残ることを動かして確かめるテストと組み合わせる。
根拠: 実装で書く

#### Scenario: 同期の片付けにローカルの表を足してしまう
- **WHEN** `write.go` の消す処理に `DELETE FROM desk_tasks` を書く
- **THEN** archtest が失敗する

### Requirement: ローカルの表の移行
ローカルの表 (`desk_projects`・`desk_sections`・`desk_tasks`・`desk_comments`・`desk_activity`・`desk_meta`) は、`migrations` の末尾に足す 1 つの移行で作る (MUST)。既存の表は変えない。
根拠: 実装で書く

#### Scenario: 前の版の store を開く
- **WHEN** 26 個の移行が当たった store.db を開く
- **THEN** ローカルの表ができ、キャッシュと outbox はそのまま残る

### Requirement: 読むだけで開く
`store.OpenReadOnly` は、store を `mode=ro` と `query_only` で開き、フォルダも store のファイルも作らず、移行・控え・片付けをしない (MUST)。スキーマの版がこのビルドと違えば、古いときは `ErrOlderSchema`、新しいときは `ErrNewerSchema` で開かない。読んだ文字は `store.Open` と同じく termsafe を通す。
根拠: 実装で書く (chrome-extension-view design-read.md 4 章)

#### Scenario: store が無い
- **WHEN** store のファイルが無い場所を読むだけで開く
- **THEN** 失敗し、フォルダもファイルもできない

#### Scenario: 古い版の store
- **WHEN** このビルドより古い版の store を読むだけで開く
- **THEN** `ErrOlderSchema` を返し、版も中身も変わらず、`backups/` に控えもできない

#### Scenario: 書き込む
- **WHEN** 読むだけで開いた store で書き込みの関数を呼ぶ
- **THEN** SQLite が断り、中身は変わらない

#### Scenario: ほかのプロセスが書いている
- **WHEN** TUI が書いている間に、読むだけで開いて読む
- **THEN** 読めて、TUI の書き込みも失敗しない

### Requirement: 今の版のまま書ける形で開く
`store.OpenCurrent` は、もうある、このビルドと同じ版の store だけを書ける形で開き、作成・移行・控え・送信の片付けをしない (MUST)。版が違えば `ErrOlderSchema` か `ErrNewerSchema` で開かない。開いたあとに版が変わったら、書き込みのトランザクションは何も書かずに失敗する。
根拠: 実装で書く (chrome-extension-view design-pull.md 10.4 章)

#### Scenario: 古い版か、無い store
- **WHEN** このビルドより古い版の store か、store の無い場所を開く
- **THEN** 失敗し、版も中身も変わらず、控えも新しいファイルもできない

#### Scenario: 開いている間の移行
- **WHEN** 開いたあとで、ほかの新しい asagao が store を移行し、それから書く
- **THEN** 書き込みは `ErrNewerSchema` で失敗し、中身は変わらない

### Requirement: 初期化は送り済みの行を未送信に数えない
承認が片付くまで残る送り済み (`sent`) の行は、初期化の未送信の件数・断る判断・JSON への書き出し・破棄した変更・監査の記録のどれにも入れずに消す (MUST)。GitHub のログアウトとアカウントの切り替えで GitHub の行を消すときも同じ。
根拠: Issue #393; store/reset.go; reset_backup.go (`asanaUndelivered`); gh_outbox.go (`discardGitHubOpsTx`); TestResetLeavesSentEntriesOut, TestGitHubLogoutLeavesSentEntriesOut, TestGitHubLogoutKeepsTheIssueMade

#### Scenario: 送り済みの行と未送信の行がある
- **WHEN** 1 件が送り済み、1 件が断られた承認がある store を初期化する
- **THEN** 未送信は 1 件と数え、破棄した変更に残るのも断られた 1 件だけになる

#### Scenario: 送り済みの行だけがある
- **WHEN** outbox に送り済みの行だけがある store を、確認なしで初期化する
- **THEN** 断られずに初期化され、破棄した変更にも監査の記録にも、捨てたとは残らない

## 未確認

- キャッシュより新しいスキーマのファイルを、古いバイナリで読み書きして安全か。
- `-wal` と `-shm` のファイルの権限。

## テストで確かめていない振る舞い (コードから読める)

- キャッシュより新しいスキーマのファイル (`user_version` が移行の数以上) を開くと、何も言わずに開く (store.go:131-133)。
- DB ファイルを 0600 で作ること (store.go:29)。既にあるファイルの権限は変えない。
