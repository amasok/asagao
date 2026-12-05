#!/usr/bin/env bash
# openspec-guard.sh の確認。一時ディレクトリの git リポジトリで、止めるべきものを止め、
# 通すべきものを通すかを見る。
set -euo pipefail

guard="$(cd "$(dirname "$0")" && pwd)/openspec-guard.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

repo="$tmp/repo"
git init -q -b main "$repo"
git -C "$repo" -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m init
mkdir -p "$repo/openspec" "$repo/internal/store"
git -C "$repo" checkout -q -b feature
ln -s "$repo" "$tmp/link"

fail() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }

decide() { # decide <file_path>: deny か allow
	local out
	out=$(printf '{"tool_input":{"file_path":"%s"}}' "$1" | "$guard")
	case "$out" in *'"deny"'*) echo deny ;; *) echo allow ;; esac
}

[ "$(decide "$repo/internal/store/x.go")" = deny ] || fail "feature ブランチの internal/*.go が通った"
[ "$(decide "$repo/internal/new/dir/x.go")" = deny ] || fail "まだ無いディレクトリの .go が通った"
[ "$(decide "$tmp/link/internal/store/x.go")" = deny ] || fail "シンボリックリンクを通したパスで通った"
[ "$(decide "$repo/docs/x.go")" = allow ] || fail "cmd/・internal/ の外が止まった"
[ "$(decide "$repo/internal/store/x.md")" = allow ] || fail ".go 以外が止まった"

mkdir -p "$repo/openspec/changes/c"
touch "$repo/openspec/changes/c/APPROVED"
[ "$(decide "$repo/internal/store/x.go")" = allow ] || fail "APPROVED があるのに止まった"
rm "$repo/openspec/changes/c/APPROVED"

# main に取り込み済みの APPROVED: 変更の名前で始まるブランチだけ通す。
git -C "$repo" checkout -q main
mkdir -p "$repo/openspec/changes/self-review" "$repo/openspec/changes/archive"
touch "$repo/openspec/changes/self-review/APPROVED" "$repo/openspec/changes/archive/APPROVED"
git -C "$repo" add openspec
git -C "$repo" -c user.name=t -c user.email=t@example.com commit -q -m approve
git -C "$repo" checkout -q -b self-review-1-1
[ "$(decide "$repo/internal/store/x.go")" = allow ] || fail "承認済みの変更のブランチで止まった"
git -C "$repo" checkout -q -b other-feature main
[ "$(decide "$repo/internal/store/x.go")" = deny ] || fail "承認済みの変更と関係のないブランチが通った"
git -C "$repo" checkout -q -b self-reviewer main
[ "$(decide "$repo/internal/store/x.go")" = deny ] || fail "変更の名前を前に含むだけのブランチが通った"
git -C "$repo" checkout -q -b archive-x main
[ "$(decide "$repo/internal/store/x.go")" = deny ] || fail "archive の名前のブランチが通った"
git -C "$repo" checkout -q feature

git -C "$repo" checkout -q -b fix-12
[ "$(decide "$repo/internal/store/x.go")" = allow ] || fail "fix- のブランチで止まった"

git -C "$repo" checkout -q -b mut-feature feature
[ "$(decide "$repo/internal/store/x.go")" = allow ] || fail "mut- のブランチ (/mutation) で止まった"
git -C "$repo" checkout -q --detach feature
[ "$(decide "$repo/internal/store/x.go")" = deny ] || fail "ブランチの無い (detach) worktree で通った"

echo "ok: openspec-guard"
