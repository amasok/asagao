#!/usr/bin/env bash
# land.sh: 作業ブランチを main に取り込み、確かめて、PR にする。
#
#   scripts/land.sh merge <branch>...
#       main に各ブランチを --no-ff で取り込み、build / vet / test -race を回す。
#       通ったら、そのブランチの worktree (パスはブランチ名と違ってよい) とローカルのブランチを消す。
#       push はしない。
#   scripts/land.sh pr <pr-branch> <title> <body-file>
#       ローカルの main を origin/<pr-branch> として push し、PR を作って CI を待つ。
#       ローカルの main は戻さない (マージ後の git pull で揃う)。
#   scripts/land.sh status
#       worktree の一覧・main と origin/main の差・開いている PR とその CI を、短く 1 回で出す。
#
# マージコミットの末尾に付ける trailer は、環境変数 LAND_TRAILERS (改行区切り) で渡す。
# 空なら LAND_DEFAULT_TRAILER を付ける。
# 出力は、失敗とまとめだけに絞っている。
set -euo pipefail

root=$(git rev-parse --show-toplevel)
cd "$root"

die() { echo "land: $*" >&2; exit 1; }

LAND_PR_INITIAL_WAIT=${LAND_PR_INITIAL_WAIT:-10}
LAND_PR_RECHECK_WAIT=${LAND_PR_RECHECK_WAIT:-20}
LAND_DEFAULT_TRAILER='Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>'
# 大きな push が HTTP 400 で落ちるのを避ける (150 MiB)。
LAND_POST_BUFFER=${LAND_POST_BUFFER:-157286400}

has_no_checks() {
	local out
	out=$(gh pr checks "$1" 2>&1 || true)
	[[ "$out" == *"no checks reported"* ]]
}

# worktree_of <branch>: そのブランチを開いている worktree のパス (無ければ空)。
worktree_of() {
	git worktree list --porcelain | awk -v ref="refs/heads/$1" '
		/^worktree / { path = substr($0, 10) }
		$0 == "branch " ref { print path; exit }'
}

check() {
	echo "== build / vet"
	go build ./... && go vet ./...
	echo "== test -race"
	local out
	# -race で一番長い store・mcpserver はそれぞれ 4 分ほど (#146)。全パッケージを並べて
	# 回すと遅くなるので、既定の 10 分より長めの上限を明示する。
	if ! out=$(go test -race -timeout 20m ./... 2>&1); then
		echo "$out" | grep -v '^ok\|no test files'
		die "テストが失敗しました"
	fi
	echo "ok"
}

status() {
	echo "== worktree"
	local path="" branch="" line base
	# パスは、最初の worktree (リポジトリの本体) からの相対で出す。
	base=$(git worktree list --porcelain | sed -n '1s/^worktree //p')
	while IFS= read -r line; do
		case "$line" in
		"worktree "*) path=${line#worktree } branch="(detached)" ;;
		"branch refs/heads/"*) branch=${line#branch refs/heads/} ;;
		"")
			[ -n "$path" ] || continue
			local rel=${path#"$base"/} ahead="" dirty=""
			[ "$path" = "$base" ] && rel="."
			if [ "$branch" != main ] && [ "$branch" != "(detached)" ]; then
				ahead=" +$(git rev-list --count "main..$branch" 2>/dev/null || echo '?')"
			fi
			[ -n "$(git -C "$path" status --porcelain 2>/dev/null)" ] && dirty=" 未コミットあり"
			echo "  $rel [$branch]$ahead$dirty"
			path=""
			;;
		esac
	done < <(git worktree list --porcelain; echo)

	echo "== main と origin/main"
	if git fetch -q origin main 2>/dev/null; then
		echo "  先 $(git rev-list --count origin/main..main)・後 $(git rev-list --count main..origin/main)"
	else
		echo "  origin を取れませんでした (前に取った origin/main と比べると 先 $(git rev-list --count origin/main..main 2>/dev/null || echo '?'))"
	fi

	echo "== 開いている PR"
	# jq は gh に入っているものを使う (--jq)。タイトルとブランチの端末の制御文字 (C0・DEL・C1) と書式の文字 (双方向の制御など) は落とす (#183)。
	gh pr list --state open --json number,title,headRefName,statusCheckRollup --jq '
		if length == 0 then "  なし" else .[] |
		([.statusCheckRollup[]? | (.conclusion // .state // "") | ascii_upcase]) as $c |
		(if ($c | length) == 0 then "none"
		 elif any($c[]; . == "FAILURE" or . == "ERROR" or . == "CANCELLED" or . == "TIMED_OUT" or . == "ACTION_REQUIRED" or . == "STARTUP_FAILURE") then "fail"
		 elif any($c[]; . == "" or . == "PENDING" or . == "EXPECTED" or . == "QUEUED" or . == "IN_PROGRESS") then "pending"
		 else "pass" end) as $ci |
		"  #\(.number) [\(.headRefName | gsub("[\\p{Cc}\\p{Cf}]"; ""))] \(.title | gsub("[\\p{Cc}\\p{Cf}]"; "")) CI: \($ci)" end' 2>/dev/null ||
		echo "  gh で取れませんでした"
}

cmd=${1:-}; shift || true
case "$cmd" in
merge)
	[ $# -ge 1 ] || die "usage: land.sh merge <branch>..."
	[ "$(git branch --show-current)" = main ] || die "main にいません"
	[ -z "$(git status --porcelain --untracked-files=no)" ] || die "main に未コミットの変更があります"
	trailers=${LAND_TRAILERS:-$LAND_DEFAULT_TRAILER}
	[ -n "${LAND_TRAILERS:-}" ] || echo "land: LAND_TRAILERS が空なので、既定の trailer ($LAND_DEFAULT_TRAILER) を付けます" >&2
	for b in "$@"; do
		wt=$(worktree_of "$b")
		if [ -n "$wt" ] && [ "$wt" != "$root" ] && [ -n "$(git -C "$wt" status --porcelain)" ]; then
			die "$wt ($b) に未コミットの変更があります"
		fi
	done
	for b in "$@"; do
		msg=$(printf '%s\n\n%s' "Merge branch '$b'" "$trailers")
		echo "== merge $b ($(git rev-list --count "main..$b") commits)"
		git merge --no-ff -q "$b" -m "$msg" || die "$b の取り込みでぶつかりました。解決してから再実行してください"
	done
	check
	for b in "$@"; do
		wt=$(worktree_of "$b")
		if [ -n "$wt" ] && [ "$wt" != "$root" ]; then
			git worktree remove "$wt" || die "$wt を片付けられませんでした (lock されている?)。手で消してから、ブランチ $b を消してください"
		fi
		# -d は upstream (origin/main) に入っているかで判定し、push 前は失敗する。
		# main に取り込めたことを確かめてから -D で消す。
		git merge-base --is-ancestor "$b" HEAD || die "$b が main に入っていません"
		git branch -D -q "$b"
	done
	git worktree prune
	echo "== main は origin より $(git rev-list --count origin/main..main) コミット先。push はしていません"
	;;
pr)
	[ $# -eq 3 ] || die "usage: land.sh pr <pr-branch> <title> <body-file>"
	[ "$(git branch --show-current)" = main ] || die "main にいません"
	git -c http.postBuffer="$LAND_POST_BUFFER" push -q origin "main:refs/heads/$1"
	url=$(gh pr create --base main --head "$1" --title "$2" --body-file "$3")
	echo "$url"
	sleep "$LAND_PR_INITIAL_WAIT"
	# 文書だけの PR では CI が回らない (ci.yml の paths)。そのときは待たない。
	# 作った直後はまだ登録されていないことがあるので、少し待って確かめ直す。
	if has_no_checks "$url" && sleep "$LAND_PR_RECHECK_WAIT" && has_no_checks "$url"; then
		echo "CI: none (文書だけの変更)"
	else
		if gh pr checks "$url" --watch --fail-fast >/dev/null 2>&1; then
			echo "CI: pass"
		else
			summary=$(gh pr checks "$url" 2>&1 || true)
			printf '%s\n' "$summary" | grep -v 'pass' || true
			die "CI が失敗しました"
		fi
	fi
	;;
status)
	status
	;;
*)
	die "usage: land.sh merge <branch>... | pr <pr-branch> <title> <body-file> | status"
	;;
esac
