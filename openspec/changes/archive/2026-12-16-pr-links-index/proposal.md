# PR とタスクの結び付けをまとめて読む (Issue #266)

読み取りを足す変更。スキーマの移行は無い (`item_links` と `gh_pulls` を読むだけ)。書き込みは無い。

## なぜ

- 外のツールから、PR とタスクの結び付けを索引として使いたい (例: ローカルで結んだ他人の PR を、自分のタスクのプロジェクトに振り分ける)。
- 今はタスクごと (`task show <gid> --json` の `pull_requests`) か、PR ごと (`pr show <PR> --json` の `tasks`) に呼ぶしかない。PR が数百件あると全部には呼べず、呼ぶ側で「今レビューを頼まれている PR」などに絞るので、依頼が外れた PR は手で結んでいても読まれなくなる。

## 何を変えるか

- **CLI** (design.md 2 章): `asagao pr links [--repo <owner/name>]...` を足す。キャッシュにある PR とタスクの組を 1 回で全部返す (`--json` は配列、無ければ 1 組 1 行の表)。組ごとに PR (`id`・`repo`・`number`・`state`・`author` など)、タスク (Asana の gid か `desk:…`)、結び方 (`link`)、手で結んだ主 (`actor`)、手で外したか (`removed`) を出す。
- **MCP** (design.md 3 章): 読むだけのツール `list_pull_request_links` を足す。引数と返す組は CLI と同じ。`--read-only` でも出す。
- **同じ読み出しを使う** (design.md 4 章): 組を作る SQL を store の 1 つの関数にまとめ、`task show` の `pull_requests` (`TaskPulls`)・`pr show` の `tasks` (`GitHubLinkedTasks`)・新しい一覧のどれもがそれを通す。`removed: false` の組が前の 2 つと一致することを、作りで保証し、テストで確かめる。
- **文書** (design.md 5 章): `docs/cli.md`・`docs/mcp.md`・`docs/github.md`・`docs/agents.md` と英語版。

## 変えないこと

- ネットワークに出ない。Asana にも GitHub にも問い合わせない (キャッシュだけ。`--offline` のフラグは要らない)。
- `task show`・`pr show`・`get_task`・`get_pull_request_reviews` の出力と、TUI の表示。
- 結び付けの決まり (本文から読む・手で結ぶ・外す・手元のタスクの扱い)。GitHub を使っていないときの出力 (組が無いので `[]`)。

## やらないこと

- TUI に一覧の画面を足すこと (TUI はタスクの詳細と一覧の印で足りている)。
- 絞り込み (`--repo` 以外)、並べ替えの指定、ページ分け。
- 結び付けの書き込み (今の `pr link`・`pr unlink`・`link_pull_request` で足りる)。
