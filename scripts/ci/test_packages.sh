#!/usr/bin/env bash
# CI の test の組 (ci.yml の matrix.group) のパッケージを 1 行ずつ出す。
#
#   scripts/ci/test_packages.sh <組>
#   scripts/ci/test_packages.sh <組>-<n>/<全体の数>
#
# 1 つで長くかかるパッケージは、テストの名前の順に 1 つずつ配って分ける (例: store-1/3)。
# このときは、go test の -run も出す。分けられるのは、パッケージが 1 つだけの組。
#
# 重いパッケージを名前で組に分け、残りは全部 rest に入れる。新しいパッケージはひとりでに rest に入る。
# cmd/asagao と internal/archtest は、どの組にも入れない (ci.yml が rest で別に走らせる)。
set -euo pipefail

group_of() {
	case "$1" in
	tui) echo 'internal/tui' ;;
	store) echo 'internal/store' ;;
	mcp) echo 'internal/mcpserver' ;;
	cli) echo 'internal/cli' ;;
	richtext) echo 'internal/richtext' ;;
	app) echo 'internal/app|internal/sync|internal/ghsync' ;;
	*) return 1 ;;
	esac
}

all=$(go list ./...)
if [ "${1:-}" = rest ]; then
	named='cmd/asagao|internal/archtest'
	for g in tui store mcp cli richtext app; do named="$named|$(group_of "$g")"; done
	grep -vE "/asagao/($named)\$" <<<"$all"
	exit
fi

group=${1:-}
part=
if [[ "$group" == *-* ]]; then
	part=${group#*-}
	group=${group%%-*}
fi
want=$(group_of "$group") || { echo "test_packages: 知らない組です: ${1:-}" >&2; exit 1; }
if [ -n "$part" ]; then
	n=${part%/*} of=${part#*/}
	if ! [[ "$part" =~ ^[1-9]/[1-9]$ ]] || ((n > of)) || [[ "$want" == *'|'* ]]; then
		echo "test_packages: 分け方が正しくありません: $1" >&2
		exit 1
	fi
fi
grep -E "/asagao/($want)\$" <<<"$all"
if [ -n "$part" ]; then
	names=$(sed -nE 's/^func ((Test|Example|Fuzz)[A-Za-z0-9_]*)\(.*/\1/p' "$want"/*_test.go |
		grep -vx TestMain | LC_ALL=C sort -u | awk -v n="$n" -v of="$of" 'NR % of == n % of' | paste -sd '|' -)
	echo "-run=^($names)\$"
fi
