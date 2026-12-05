#!/usr/bin/env bash
# check_design_size.sh の確認。
set -euo pipefail

check="$(cd "$(dirname "$0")" && pwd)/check_design_size.sh"
base=$(mktemp -d)
trap 'rm -rf "$base"' EXIT
tmp="$base/re[po] *" # グロブの文字を含むパスでも archive を除けるか

fail() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }
big() { mkdir -p "$(dirname "$1")"; head -c 25601 /dev/zero | tr '\0' 'x' >"$1"; }
ok_size() { mkdir -p "$(dirname "$1")"; head -c 25600 /dev/zero | tr '\0' 'x' >"$1"; }

bash "$check" "$tmp" || fail "openspec/changes が無いのに失敗した"

ok_size "$tmp/openspec/changes/a/design.md"
big "$tmp/openspec/changes/archive/2026-01-01-a/design.md"
big "$tmp/openspec/changes/a/proposal.md"
bash "$check" "$tmp" || fail "25600 バイトちょうど・archive・design 以外で失敗した"

big "$tmp/openspec/changes/b/design.md"
if out=$(bash "$check" "$tmp" 2>&1); then fail "25601 バイトの design.md が通った"; fi
case "$out" in *"openspec/changes/b/design.md"*) ;; *) fail "失敗の文にファイルの名前が無い: $out" ;; esac
rm "$tmp/openspec/changes/b/design.md"

big "$tmp/openspec/changes/b/design-stage-1.md"
if bash "$check" "$tmp" 2>/dev/null; then fail "分けたファイル (design-*.md) の大きすぎが通った"; fi

echo "ok: check_design_size"
