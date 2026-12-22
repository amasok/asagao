#!/usr/bin/env bash
# CI の test の組 (ci.yml の matrix.group) のパッケージを 1 行ずつ出す。
#
#   scripts/ci/test_packages.sh <組>
#
# 重いパッケージを名前で組に分け、残りは全部 rest に入れる。新しいパッケージはひとりでに rest に入る。
# cmd/asagao と internal/archtest は、どの組にも入れない (ci.yml が rest で別に走らせる)。
set -euo pipefail

group_of() {
	case "$1" in
	tui) echo 'internal/tui' ;;
	store) echo 'internal/store|internal/richtext' ;;
	mcp) echo 'internal/mcpserver|internal/ghsync' ;;
	cli) echo 'internal/cli|internal/app|internal/sync' ;;
	*) return 1 ;;
	esac
}

all=$(go list ./...)
if [ "${1:-}" = rest ]; then
	named='cmd/asagao|internal/archtest'
	for g in tui store mcp cli; do named="$named|$(group_of "$g")"; done
	grep -vE "/asagao/($named)\$" <<<"$all"
else
	want=$(group_of "${1:-}") || { echo "test_packages: 知らない組です: ${1:-}" >&2; exit 1; }
	grep -E "/asagao/($want)\$" <<<"$all"
fi
