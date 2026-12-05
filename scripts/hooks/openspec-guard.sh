#!/usr/bin/env bash
# openspec-guard: Claude Code の PreToolUse フック (Edit|Write|MultiEdit)。
#
# 機能の作業で、設計 (openspec の変更) をユーザーが承認する前に Go のコードを
# 書き始めないようにする。cmd/・internal/ の .go を書き換えようとしたとき、
# そのブランチが main に対して openspec/changes の下に APPROVED を足していなければ止める。
#
# 通すもの:
#   - cmd/・internal/ の外のファイル、.go 以外のファイル
#   - ブランチ名が fix- / fix/ で始まる (不具合の修正。設計は要らない)
#   - ブランチ名が mut- で始まる (/mutation スキルの一時の worktree。わざと壊して、捨てる)
#   - マージの途中 (MERGE_HEAD がある。ぶつかったところの解決)
#   - main と比べて openspec/changes/**/APPROVED が足されている
#     (コミット済み・未コミット・アーカイブ後の archive/ の下のどれでもよい)
#   - ブランチ名が <変更>-… で、main に取り込み済みの openspec/changes/<変更>/APPROVED がある
#     (設計を先に main に取り込み、段階ごとのブランチで実装するとき。例: local-self-review-1-1)
#
# APPROVED は、ユーザーが設計を確かめたあとにリーダーが置く。実装担当は自分で置かない。
set -u

input=$(cat)
file=$(printf '%s' "$input" | python3 -c 'import json,sys
try:
    d = json.load(sys.stdin)
except Exception:
    sys.exit(0)
print((d.get("tool_input") or {}).get("file_path", ""))')

[ -n "$file" ] || exit 0
case "$file" in *.go) ;; *) exit 0 ;; esac

dir=$(dirname "$file")
# まだ無いディレクトリに新しいファイルを書くときは、ある所までさかのぼる。
while [ ! -d "$dir" ] && [ "$dir" != "/" ]; do dir=$(dirname "$dir"); done
top=$(git -C "$dir" rev-parse --show-toplevel 2>/dev/null) || exit 0
# top はシンボリックリンクを解決したパスなので、file も解決したディレクトリで比べる
# (/tmp と /private/tmp のような、リンクを通したパスですり抜けないように)。
real=$(cd "$dir" 2>/dev/null && pwd -P) || exit 0
file="$real${file#"$dir"}"

# このガードは asagao のリポジトリ (openspec を使う) にだけ効かせる。
[ -d "$top/openspec" ] || exit 0

case "$file" in
"$top"/cmd/* | "$top"/internal/*) ;;
*) exit 0 ;;
esac

branch=$(git -C "$top" branch --show-current 2>/dev/null)
case "$branch" in fix-* | fix/* | mut-*) exit 0 ;; esac

gitdir=$(git -C "$top" rev-parse --git-dir 2>/dev/null)
case "$gitdir" in /*) ;; *) gitdir="$top/$gitdir" ;; esac
[ -f "$gitdir/MERGE_HEAD" ] && exit 0

approved=$(
	{
		# 足したものだけを見る (main にあってこのブランチに無い APPROVED は、消したものとして出るので除く)。
		git -C "$top" diff --name-only --diff-filter=ACMR main -- openspec/changes 2>/dev/null
		git -C "$top" ls-files --others --exclude-standard -- openspec/changes 2>/dev/null
	} | grep -E '(^|/)APPROVED$' | head -1
)
[ -n "$approved" ] && exit 0

# 取り込み済みの承認: ブランチ名が承認済みの変更の名前で始まる (archive/ の下は除く)。
for f in "$top"/openspec/changes/*/APPROVED; do
	[ -f "$f" ] || continue
	change=$(basename "$(dirname "$f")")
	[ "$change" = archive ] && continue
	case "$branch" in "$change" | "$change"-*) exit 0 ;; esac
done

reason="openspec-guard: ブランチ ${branch:-(不明)} には、承認済みの設計 (openspec/changes/<変更>/APPROVED) がありません。機能の作業は、openspec で設計を書いてレビューし、ユーザーが確かめてリーダーが APPROVED を置いてから実装します。承認済みの変更を実装するなら、ブランチ名を <変更>-… (例: local-self-review-1-1) にしてください。不具合の修正なら、ブランチ名を fix-<Issue 番号> にしてください。/mutation の一時の worktree なら、--detach ではなく -b mut-<元のブランチ> で作ってください。止まった理由が分からなければ、リーダーに SendMessage で聞いてください。"

python3 -c 'import json,sys
print(json.dumps({"hookSpecificOutput": {
    "hookEventName": "PreToolUse",
    "permissionDecision": "deny",
    "permissionDecisionReason": sys.argv[1]}}, ensure_ascii=False))' "$reason"
exit 0
