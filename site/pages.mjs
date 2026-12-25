// サイトのまとまりと、docs/*.md の分け方の表。分け方を変えるときは、ここだけを直す。
//
//   { path, src, take, title?, nav?, intro? }
//     path   サイトでの場所 (tui/detail → /tui/detail。index はまとまりの入口)
//     src    元の文書 (docs/ の中)
//     take   このページに入れる見出し。元の文書の見出しの文字を、そのまま書く。下の見出しも付いてくる
//            (ほかのページが take している見出しは除く)。同じ文字の見出しが 2 つあるときは「上の見出し > 見出し」。
//            '*' なら文書を丸ごと
//     intro  true なら、文書の題と、最初の ## より前の文も入れる
//     title  ページの題 (見出しを 2 つ以上入れるときは要る。1 つなら、無ければその見出しが題になる)
//     nav    左の一覧に出す短い名前 (省くと題)
//     holds  中身が無い見出し (下の見出しだけがあるもの)。ここへのリンクは、このページを開く
//
// 元の文書に見出しが増えて、どのページにも入らないときは、その文書の「そのほか」のページに出して
// 知らせる。ここに書いた見出しが元の文書から消えたときは、生成が失敗する。

const page = (path, src, take, more = {}) => ({ path, src, take, ...more })

export const groups = [
  {
    title: 'はじめる',
    items: [
      page('start', 'getting-started.md', '*', { nav: 'インストールから最初の同期まで' }),
      { path: 'howto', content: 'howto.md', nav: 'やりたいことから探す' },
      { path: 'keys', content: 'keys.md', nav: 'キーの早見表' },
    ],
  },
  {
    title: 'TUI',
    items: [
      page('tui/index', 'tui.md', ['使う場面ごとの動き'], { intro: true, nav: 'TUI の入口' }),
      page('tui/screen', 'tui.md', ['画面の構成']),
      page('tui/marks', 'tui.md', ['印と色の一覧']),
      page('tui/keys', 'tui.md', ['キー操作']),
      {
        title: '1 今日やることを決める',
        items: [page('tui/today', 'tui.md', ['1 今日やることを決める'], { nav: '待っているもの・受信トレイ' })],
      },
      {
        title: '2 タスクを進める',
        items: [
          page('tui/list', 'tui.md', ['タスク一覧', 'タスクの追加'], { title: '一覧で見る・タスクを足す', holds: ['2 タスクを進める'] }),
          page('tui/quick-add', 'tui.md', ['クイック追加']),
          page('tui/detail', 'tui.md', ['2 タスクを進める > 詳細'], { title: 'タスクの詳細', nav: '詳細（項目・コメント・PR）' }),
          page('tui/copy', 'tui.md', ['コピー'], { title: 'コピー・ブラウザで開く', nav: 'コピー・ブラウザで開く' }),
          page('tui/editor', 'tui.md', ['エディタで編集する']),
          page('tui/images', 'tui.md', ['画像の表示']),
        ],
      },
      {
        title: '3 見たい形にする',
        items: [
          page('tui/filter', 'tui.md', ['絞り込み'], { holds: ['3 見たい形にする'] }),
          page('tui/views', 'tui.md', ['名前付きビュー']),
          page('tui/board', 'tui.md', ['ボード']),
          page('tui/columns', 'tui.md', ['表示する項目', '2 段のグループ分け'], { title: '表示する項目とグループ分け' }),
          page('tui/calendar', 'tui.md', ['タイムライン', 'カレンダー'], { title: 'タイムラインとカレンダー' }),
        ],
      },
      {
        title: '4 まとめて変える',
        items: [page('tui/bulk', 'tui.md', ['まとめて操作'], { holds: ['4 まとめて変える'] })],
      },
      {
        title: '5 置き場所を移す',
        items: [
          page('tui/move', 'tui.md', ['上げる・写す・移すの確認', 'タスクを上下に動かす'], { title: '移す・上げる・並べ替える', holds: ['5 置き場所を移す'] }),
          page('tui/local-project', 'tui.md', ['ローカルのプロジェクト']),
        ],
      },
      {
        title: '6 AI の書き込みを決める',
        items: [
          page('tui/approval', 'tui.md', ['承認待ち'], { holds: ['6 AI の書き込みを決める'] }),
          page('tui/outbox', 'tui.md', ['未送信の変更・競合']),
        ],
      },
      {
        title: '7 エージェントと相談する',
        items: [
          page('tui/ask', 'tui.md', ['エージェントに頼む'], { holds: ['7 エージェントと相談する'] }),
          page('tui/chat', 'tui.md', ['会話の画面', '案を選ぶ', '会話の一覧'], { title: '会話の続き・案・一覧' }),
          page('tui/local-tab', 'tui.md', ['ローカルのタブ'], { nav: '⌂ ローカルのタブ' }),
        ],
      },
      {
        title: '8 プロジェクトを回す',
        items: [
          page('tui/project', 'tui.md', ['プロジェクトの概要とブリーフ', 'ゴールとポートフォリオ', '進み具合と置き場所が見つからない'], { title: '概要・ゴール・進み具合', holds: ['8 プロジェクトを回す'] }),
          page('tui/github', 'tui.md', ['GitHub の Project'], { nav: 'TUI で見る GitHub の Project' }),
        ],
      },
      {
        title: '9 振り返る・困ったとき',
        items: [page('tui/activity', 'tui.md', ['9 振り返る・困ったとき'], { nav: 'ローカルの動き' })],
      },
      {
        title: '起動・外からの操作・設定',
        items: [
          page('tui/launch', 'tui.md', ['始める場所を決める']),
          page('tui/remote', 'tui.md', ['動いている TUI に開く先を渡す'], { nav: '外から開く・終わらせる' }),
          page('tui/config', 'tui.md', ['見た目とキーの設定']),
          page('tui/classic', 'tui.md', ['前のキー（classic）との対応'], { nav: '前のキーとの対応' }),
        ],
      },
    ],
  },
  {
    title: 'コマンド (CLI)',
    items: [
      page('cli/index', 'cli.md', ['コマンド一覧'], { intro: true, nav: 'CLI の入口' }),
      page('cli/login', 'cli.md', ['ログインと同期']),
      page('cli/find', 'cli.md', ['タスクを見る・探す']),
      page('cli/edit', 'cli.md', ['タスクを変える', '追記と確認札（task field）'], { title: 'タスクを変える・追記する' }),
      page('cli/comment', 'cli.md', ['コメントと作業時間', 'セクションとタグ'], { title: 'コメント・作業時間・セクション・タグ' }),
      page('cli/project', 'cli.md', ['プロジェクト', 'ゴール・ポートフォリオ・テンプレート'], { title: 'プロジェクト・ゴール・テンプレート' }),
      page('cli/inbox', 'cli.md', ['受信トレイと未送信の変更']),
      page('cli/github', 'cli.md', ['GitHub の PR', 'GitHub の Project'], { title: 'GitHub のコマンド' }),
      page('cli/open', 'cli.md', ['`asagao open`']),
      page('cli/quit', 'cli.md', ['`asagao quit`']),
      page('cli/others', 'cli.md', ['そのほか', '削除のコマンドと確認（`rm` / `delete`・`--yes`）', '`--json` のときのエラー'], { title: 'そのほかのコマンド・削除・エラー' }),
      page('cli/git', 'cli.md', ['git 連携']),
      page('cli/api', 'cli.md', ['API を直接呼ぶ', '書き込みの記録'], { title: 'API を直接呼ぶ・書き込みの記録' }),
    ],
  },
  {
    title: 'AI エージェント',
    items: [
      page('agents/index', 'agents.md', ['`.asana.json`', '`--dry-run`'], { intro: true, nav: 'エージェントの入口' }),
      page('agents/claude-md', 'agents.md', ['CLAUDE.md に貼るブロック']),
      page('agents/notes', 'agents.md', ['作業メモにローカルのタスクを使う'], { nav: '作業メモにローカルを使う' }),
      page('agents/ask', 'agents.md', ['タスクについてエージェントに聞く（`[agent]`）'], { nav: 'タスクについて聞く' }),
      page('agents/ask-setup', 'agents.md', ['設定', '共有フォルダで受け渡す（`exchange_dir`）', 'MCP から'], { title: '聞くエージェントの設定' }),
      page('agents/boards', 'agents.md', ['Asana と GitHub の Project をまとめて見る', 'GitHub の PR とつなぐ'], { title: 'GitHub と一緒に使う' }),
      {
        title: '安全に書かせる',
        items: [
          page('agents/approval', 'agents.md', ['書き込みを承認してから送る（`[write] approval`）'], { nav: '承認してから送る' }),
          page('agents/confirm', 'agents.md', ['カスタムフィールドに追記する・前と後を確かめてから書く', '確認札を必須にする（`[write] require_confirm`）'], { title: '追記・確認札' }),
          page('agents/privacy', 'agents.md', ['人の名前を伏せる（`--redact`・`redact`）', '書き込みの記録（`[audit]`）'], { title: '人の名前を伏せる・書き込みを記録する' }),
          page('agents/explain', 'agents.md', ['タスクの説明を自分のコマンドで開く（`[explain]`）'], { nav: '説明を開くコマンドとエージェント' }),
          page('agents/sandbox', 'agents.md', ['コンテナのエージェントに渡すとき', 'サンドボックスのエージェントにファイルで渡す'], { title: 'コンテナ・サンドボックスに渡す' }),
        ],
      },
      {
        title: 'MCP サーバー',
        items: [
          page('mcp/index', 'mcp.md', [], { intro: true, nav: 'MCP の入口' }),
          page('mcp/groups', 'mcp.md', ['道具の組（`--tools`）']),
          page('mcp/read', 'mcp.md', ['ツール'], { title: 'MCP の読むツール', nav: '読むツール' }),
          page('mcp/write', 'mcp.md', ['書く', '削除の `dry_run`', 'カスタムフィールドの追記と確認札', '`create_task` の種類とカスタムフィールド', '書き込みの記録'], { title: '書くツール' }),
          page('mcp/approval', 'mcp.md', ['承認待ち（`[write] approval`）']),
          page('mcp/local', 'mcp.md', ['ローカルのタスク'], { title: 'ローカルのタスクのツール (MCP)', nav: 'ローカルのタスク (MCP)' }),
          page('mcp/github', 'mcp.md', ['GitHub の PR', 'GitHub の Project'], { title: 'GitHub のツール' }),
          page('mcp/limit', 'mcp.md', ['書き込みを絞る（`--allow-write`）', '何も送らない（`--pull-only`）'], { title: '書き込みを絞る・送らない' }),
          page('mcp/permissions', 'mcp.md', ['許可の設定（Claude Code）', '道具名に接頭辞を付ける（`--tool-prefix`）', '添付できるフォルダ'], { title: '許可・道具名・添付の設定' }),
          page('mcp/output', 'mcp.md', ['結果をファイルに書き出す（`out`）', '人の名前を伏せる（`redact`）'], { title: 'ファイルに書き出す・名前を伏せる' }),
          page('mcp/prompts', 'mcp.md', ['プロンプト']),
          page('mcp/instructions', 'mcp.md', ['instructions'], { nav: 'instructions の全文' }),
          page('mcp/sbx', 'mcp.md', ['Docker Sandboxes（sbx）の中の Claude Code から使う'], { nav: 'Docker Sandboxes から使う' }),
        ],
      },
    ],
  },
  {
    title: 'ブラウザ',
    items: [
      page('chrome/index', 'chrome.md', ['入れる', '見えるもの', '隠す', '設定', '新しくする', '外す'], { intro: true, nav: 'Chrome の拡張' }),
      page('chrome/help', 'chrome.md', ['つながらないとき', '安全'], { title: 'Chrome の拡張がつながらないとき・安全' }),
      page('web', 'web.md', '*', { nav: 'asagao web で承認する' }),
    ],
  },
  {
    title: 'しくみと機能',
    items: [
      {
        title: 'ローカルだけのタスク',
        items: [
          page('local/index', 'local.md', ['ローカルだけのタスクとは', '使いどころ', '仕組み'], { intro: true, nav: 'ローカルだけのタスクとは' }),
          page('local/marks', 'local.md', ['画面での見分け方']),
          page('local/create', 'local.md', ['手順'], { title: 'ローカルのタスクの手順', nav: '手順（作る・付ける・担当）' }),
          page('local/send', 'local.md', ['上げる（Asana に送る）', 'GitHub に送る', '写す・移す', 'Asana のタスクを並べる（参照）'], { title: '上げる・写す・並べる' }),
          page('local/undo', 'local.md', ['エージェントとの会話の案から作る', '消す・戻す'], { title: '案から作る・消す・戻す' }),
          page('local/watch', 'local.md', ['ローカルの動きを外から読む', '返事待ち'], { title: '外から読む・見張る・返事待ち' }),
          page('local/safety', 'local.md', ['データの安全']),
          page('local/faq', 'local.md', ['よくある問い']),
        ],
      },
      {
        title: '同期とオフライン',
        items: [
          page('sync/index', 'sync.md', ['プロジェクトのタスクは開いたときに取る', 'ローカルだけのデータ', 'asagao を更新したら'], { intro: true, nav: '同期のしくみ' }),
          page('sync/offline', 'sync.md', ['オフライン編集']),
          page('sync/search', 'sync.md', ['キャッシュにないタスクを探す']),
          page('sync/changes', 'sync.md', ['自分のタスクの変更の記録']),
          page('sync/export', 'sync.md', ['定期的に同期してファイルに書き出す']),
        ],
      },
      {
        title: 'GitHub',
        items: [
          page('github/index', 'github.md', ['ログイン', '設定（`[github]`）'], { intro: true, nav: 'GitHub につなぐ' }),
          page('github/links', 'github.md', ['タスクとの結び付け方', '印の意味（TUI の一覧）'], { title: 'PR とタスクを結び付ける' }),
          page('github/projects', 'github.md', ['Projects'], { title: 'GitHub の Projects', nav: 'Project を見る' }),
          page('github/write', 'github.md', ['書き込み（フィールドを変える）', 'Issue と PR にコメントする', 'ローカルのタスクを送る'], { title: 'GitHub に書く' }),
          page('github/fetch', 'github.md', ['取る頻度とレート制限', '取れないときの表示', 'データの安全'], { title: '取る頻度・取れないとき・データの安全' }),
        ],
      },
      {
        title: 'そのほかの機能',
        items: [
          page('features/index', 'features.md', ['カスタムタイプ', 'タイムトラッキング', 'テンプレート'], { intro: true, nav: 'カスタムタイプ・作業時間・テンプレート' }),
          page('features/searches', 'features.md', ['保存した検索']),
          page('features/views', 'features.md', ['プロジェクトの名前付きビュー']),
        ],
      },
    ],
  },
  {
    title: '設定',
    items: [
      page('setup/index', 'setup.md', ['Personal Access Token でログインする（かんたん）', 'OAuth でログインする', '表示の言語', 'GitHub の PR も見る（任意）'], { intro: true, nav: 'ログイン・表示の言語' }),
      page('setup/ai', 'setup.md', ['AI が Asana にコメントを送るのを止める（任意）', '上げる前に知らせる言葉を決める（任意）', 'AI の書き込みに確認札を必須にする（任意）', 'AI の書き込みを承認してから送る（任意）', 'MCP の道具を選ぶ（任意）', 'AI のコメントの末尾に 1 行を付ける（任意）'], { title: 'AI の書き込みを守る設定' }),
      page('setup/audit', 'setup.md', ['書き込みを記録する（任意）']),
      page('setup/explain', 'setup.md', ['タスクの説明を自分のコマンドで開く（任意）'], { nav: '説明を自分のコマンドで開く' }),
      page('setup/data', 'setup.md', ['環境変数', 'データの置き場所'], { title: '環境変数とデータの置き場所' }),
      page('setup/upgrade', 'setup.md', ['更新したあと前の版に戻す', '旧名 asana-tui から'], { title: '前の版に戻す・旧名からの移行' }),
    ],
  },
  {
    title: '困ったとき',
    items: [page('help', 'troubleshooting.md', '*', { nav: '症状から探す' })],
  },
]

// サイトに出さない文書 (目次。サイトでは左の一覧とトップが代わりをする)。
export const skipped = ['README.md']

// キーの早見表の組。docs/tui.md の「キー」の表を、ある見出しの下から集める。ここに無い見出しの表は
// 最後の「そのほかの画面」に出る。
export const keySheet = {
  src: 'tui.md',
  except: ['前のキー（classic）との対応'],
  groups: [
    { title: 'どの画面でも', from: ['する', '見る', '頼む・決める', '移動', 'ほかの操作（space）'] },
    { title: '一覧', from: ['タスク一覧', 'タスクの追加', '絞り込み', '2 段のグループ分け', 'まとめて操作', 'フィールドを編集', '上げる・写す・移すの確認', 'タスクを上下に動かす'] },
    { title: '詳細', from: ['詳細', 'コメントを書く', 'ローカルのタブ', '画像の表示'] },
    { title: 'サイドバーとプロジェクト', from: ['見出しとサイドバーの上のキー', 'プロジェクトの概要とブリーフ', 'ゴールとポートフォリオ'] },
    { title: 'ボード・タイムライン・カレンダー', from: ['ボード', 'タイムライン', 'カレンダー'] },
    { title: '待っているもの（承認待ち・返事待ち・未送信）', from: ['承認待ち', '書き換える・外す', '返事待ち', '未送信の変更・競合'] },
    { title: '受信トレイとローカルの動き', from: ['受信トレイ', 'ローカルの動き'] },
    { title: 'エージェントと会話', from: ['エージェントに頼む', '見張り中のエージェントに頼む', '会話の画面', '案を選ぶ'] },
  ],
}

// `x` のようなコードを、キーの形 (<kbd>) で出すか。all: 1 文字の記号も / some: 文字と一部の記号 /
// few: 続けて押すものと ctrl+ だけ (コマンドや JSON の名前と紛れる文書)。
export const keyStyle = {
  'tui.md': 'all',
  'getting-started.md': 'all',
  'features.md': 'some',
  'local.md': 'some',
  'github.md': 'some',
  'sync.md': 'some',
  'troubleshooting.md': 'some',
  'agents.md': 'some',
  'web.md': 'some',
  'chrome.md': 'some',
  'cli.md': 'few',
  'mcp.md': 'few',
  'setup.md': 'few',
}

// 元の文書の、見出しに届いていないリンク (文書#書いてある id → 本当の id)。GitHub の見出しの id は
// 「--」を残すのに、リンクには「--」が無い。元の文書が直ったら、使われていないと知らせるので消す。
export const linkFixes = {}
