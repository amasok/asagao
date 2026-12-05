#!/usr/bin/env bash
# no-shell-go-edit.sh の確認。一時ディレクトリの git リポジトリで、止めるべきものを止め、
# 通すべきものを通すかを見る。
set -euo pipefail

hook="$(cd "$(dirname "$0")" && pwd)/no-shell-go-edit.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
tmp=$(cd "$tmp" && pwd -P)

g() { git -c user.name=t -c user.email=t@example.com "$@"; }

repo="$tmp/repo"
git init -q -b main "$repo"
mkdir -p "$repo/openspec" "$repo/internal/store" "$repo/cmd/app" "$repo/docs"
printf 'package store\n' >"$repo/internal/store/x.go"
printf 'package main\n' >"$repo/cmd/app/main.go"
printf 'notes\n' >"$repo/docs/notes.md"
printf 'spec\n' >"$repo/openspec/README.md"
g -C "$repo" add .
g -C "$repo" commit -q -m init
g -C "$repo" worktree add -q "$repo/.worktrees/w" -b feature
g -C "$repo" worktree add -q "$tmp/mut-feature" -b mut-feature
ln -s "$repo" "$tmp/link"
scratch="$tmp/scratch"
mkdir -p "$scratch"
other="$tmp/other" # openspec を使わないリポジトリ
git init -q -b main "$other"
mkdir -p "$other/internal"

fail() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }

decide() { # decide <cwd> <command>: deny か allow
	local out
	out=$(python3 -c 'import json,sys; print(json.dumps({"tool_input":{"command":sys.argv[2]},"cwd":sys.argv[1]}))' "$1" "$2" | "$hook")
	case "$out" in *'"deny"'*) echo deny ;; *) echo allow ;; esac
}
deny() { [ "$(decide "$1" "$2")" = deny ] || fail "通った: (cwd=${1#"$tmp"/}) $2"; }
allow() { [ "$(decide "$1" "$2")" = allow ] || fail "止まった: (cwd=${1#"$tmp"/}) $2"; }

nl=$'\n'

# 止めるもの
deny "$repo" "sed -i 's/a/b/' internal/store/x.go"
deny "$repo" "sed -i '' -e 's/a/b/' cmd/app/main.go"
deny "$repo" "sed -Ei 's/a/b/' internal/store/x.go"
deny "$repo" "perl -pi -e 's/a/b/' internal/store/x.go"
deny "$repo" "echo x > internal/store/x.go"
deny "$repo" "echo x>internal/store/new.go"
deny "$repo" "cat >> internal/store/x.go <<'EOF'${nl}package store${nl}EOF"
deny "$repo" "printf x | tee internal/store/new.go"
deny "$repo" "cd internal/store && sed -i 's/a/b/' x.go"
deny "$scratch" "sed -i 's/a/b/' $repo/internal/store/x.go"
deny "$scratch" "echo x > $tmp/link/internal/store/x.go"
deny "$repo" "sed -i 's/a/b/' .worktrees/w/internal/store/x.go"
deny "$repo" "find internal -name '*.go' | xargs sed -i 's/a/b/'"
deny "$repo" "find . -name '*.go' -exec sed -i 's/a/b/' {} +"
deny "$repo" "python3 -c 'open(\"internal/store/x.go\", \"w\").write(\"x\")'"
deny "$repo" "python3 - <<'EOF'${nl}import pathlib${nl}pathlib.Path('internal/store/x.go').write_text('x')${nl}EOF"
deny "$repo" "python3 -c 'import glob${nl}for p in glob.glob(\"internal/**/*.go\"): open(p, \"w\")'"
deny "$repo" "for f in internal/store/*.go; do sed 's/a/b/' \$f > \$f.tmp && cat \$f.tmp > \$f; done"
# .go の文字が無い一括置換
deny "$repo" "grep -rl foo internal | xargs sed -i 's/a/b/'"
deny "$repo" "grep -rl foo internal | xargs perl -pi -e 's/a/b/'"
deny "$repo" "grep -rl foo . | xargs sed -i 's/a/b/'"
deny "$repo" "for f in \$(git ls-files internal); do sed -i 's/a/b/' \$f; done"
deny "$repo" "sed -i 's/a/b/' internal/store/*"
# sh -c・eval の中
deny "$repo" "bash -c \"sed -i 's/a/b/' internal/store/x.go\""
deny "$repo" "sh -c 'echo x > internal/store/x.go'"
deny "$repo" "eval \"echo x > internal/store/x.go\""
deny "$repo" "find internal -name '*.go' -exec sh -c 'sed s/a/b/ \"\$1\" > \"\$1.tmp\" && mv \"\$1.tmp\" \"\$1\"' _ {} \\;"

# 通すもの
allow "$repo" "gofmt -w internal/store/x.go"
allow "$repo" "goimports -w internal/store/x.go"
allow "$repo" "git mv internal/store/x.go internal/store/y.go"
allow "$repo" "mv internal/store/x.go internal/store/y.go"
allow "$repo" "cp $scratch/a.go internal/store/a.go"
allow "$repo" "sed -i 's/a/b/' $scratch/x.go"
allow "$repo" "echo x > $scratch/x.go"
allow "$scratch" "sed -i 's/a/b/' x.go && python3 -c 'open(\"y.go\", \"w\")'"
allow "$repo" "sed -i 's/foo\\.go/bar.go/' docs/notes.md"
allow "$repo" "echo x > docs/x.go"
allow "$repo" "git add internal/store/x.go && git commit -m 'Write > internal/store/x.go'"
allow "$repo" "git commit -F - <<'EOF'${nl}Fix > internal/store/x.go${nl}EOF"
allow "$repo" "git commit -m \"\$(cat <<'EOF'${nl}Fix > internal/store/x.go${nl}EOF${nl})\""
allow "$repo" "sed -n 1,20p internal/store/x.go"
allow "$repo" "grep -n foo internal/store/x.go > $scratch/out.txt 2>&1"
allow "$repo" "python3 -c 'open(\"docs/x.md\", \"w\").write(\"see internal/store/x.go here\")'"
allow "$repo" "go vet ./internal/... 2>&1 | grep x.go"
allow "$tmp/mut-feature" "sed -i 's/a/b/' internal/store/x.go"
allow "$repo" "sed -i 's/a/b/' $tmp/mut-feature/internal/store/x.go"
allow "$other" "sed -i 's/a/b/' internal/x.go"
allow "$repo" "grep -rl foo docs | xargs sed -i 's/a/b/'"
allow "$repo" "sed -i 's/a*/b/' docs/*.md"
allow "$repo" "cd internal/store && sed -i '' 's/a*/b/' notes.md"
allow "$repo" "bash scripts/land_test.sh > $scratch/out.txt 2>&1"
allow "$repo" "bash -c 'go test ./internal/... > $scratch/out.txt'"

echo "ok: no-shell-go-edit"
