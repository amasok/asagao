## Why

Asana との接続が生きたまま応答だけが来ないと、同期が送信のロックを持ったまま待ち続け、ほかのプロセスの送信も断られ続けた。リリース前のセキュリティレビューで見つかった (不具合の修正)。あわせて、asagao が動かすコマンドに Asana の秘密が環境変数で渡っていたのを止める。

## What Changes

- Asana への要求とトークンの取得・更新を、進みが 60 秒止まったら打ち切る。全体の時間の上限は付けない (大きな添付を切らないため)。
- 打ち切った書き込みは「届いたか分からない」として扱い、二重に作らない。
- git・gh・op・ブラウザや添付を開くコマンドに、`ASANA_TOKEN`・`ASANA_CLIENT_SECRET` を渡さない。

## Impact

- 仕様: sync-pull、outbox-push、auth-token
- コード: `internal/netlimit`、`internal/childenv`、`internal/auth`、`internal/asana`、コマンドを動かす adapter
