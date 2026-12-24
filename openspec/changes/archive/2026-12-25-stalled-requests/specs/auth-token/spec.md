## ADDED Requirements

### Requirement: 動かすコマンドに Asana の秘密を渡さない
git・gh・op・ブラウザや添付を開くコマンドを動かすとき、asagao は環境変数 `ASANA_TOKEN`・`ASANA_CLIENT_SECRET` を外す (MUST)。そのコマンドが使うもの (`GH_TOKEN`、`OP_SERVICE_ACCOUNT_TOKEN` など) は残す。asagao 自身と、利用者のエディタには、そのまま渡す。
根拠: internal/childenv/childenv.go; TestCommandsDoNotGetTheToken, TestGHEnvironment, TestOPWithoutAsanaSecrets

#### Scenario: gh のトークンを借りる
- **WHEN** `ASANA_TOKEN` と `GH_TOKEN` を設定して、asagao が `gh auth token` を動かす
- **THEN** gh には `GH_TOKEN` だけが渡る
