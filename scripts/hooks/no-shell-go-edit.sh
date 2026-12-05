#!/usr/bin/env bash
# no-shell-go-edit: Claude Code の PreToolUse フック (Bash)。
#
# <リポジトリの top>/cmd と <top>/internal の下の .go を、シェル (sed -i・perl -i・リダイレクト・
# tee・python の書き込みなど) で書き換えるコマンドを止める。.go は Edit / Write で書き換える。
# 理由:
#   - openspec-guard は Edit / Write しか見ないので、シェルで書くと設計の承認をすり抜ける。
#   - シェルでの一括置換は、差分を確かめずに広く書き換えてしまいやすい。
#
# 通すもの: gofmt -w・goimports -w、git mv・mv・cp、git add・git commit、.go を読むだけのコマンド、
# cmd/・internal/ の外 (.md など)、リポジトリの外 (スクラッチパッドなど)、openspec/ の無いリポジトリ、
# mut-* のブランチの worktree (/mutation)。判定は no-shell-go-edit.py。
set -u
exec python3 "$(dirname "$0")/no-shell-go-edit.py"
