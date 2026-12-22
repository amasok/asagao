# #334: ビューの名前だけを変える

`app.Views.Rename` はもうあり、TUI の `v` の窓が使っている。CLI と MCP に出す。

```
$ asagao views rename 担当者別 担当別 --project "Web サイト改修"
ビュー「担当者別」の名前を「担当別」に変えました
```

- `--project` は必須。プロジェクトの解決と `--json` は `views rm` と同じ。同じ名前があるとき・無いときのエラーも今のまま。
- 中身と、タブの並びの番号は変わらない。保存して消す方法では番号が最後に移るので、名前だけを変える道が要る。
- `Rename` を、`SaveChange`・`RemoveChange` と同じく前と後を返す `RenameChange` の薄い呼び出しにし、CLI と MCP は監査に残す。
- MCP は `rename_view` (`project`・`name`・`new_name`)。`save_view`・`delete_view` と同じ組 `view` に入れるので、既定の道具の一覧には出ず、文字数も増えない。読み取り専用のサーバーには出さない。名前の検査は `save_view` と同じ。

テスト: 番号と中身が同じ、同じ名前がある、無い名前、41 文字と改行、GitHub の Project、読み取り専用、監査の 1 行。

触るファイル: `internal/app/views.go`・`internal/cli/views.go`・`internal/mcpserver/views.go`・`toolgroups.go`・`allow.go`・`audit.go`
