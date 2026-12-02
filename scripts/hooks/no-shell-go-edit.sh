#!/usr/bin/env bash
# no-shell-go-edit: Claude Code の PreToolUse フック (Bash)。
#
# Go のファイルを sed -i・perl -i・リダイレクト・tee・python の書き込みなどで
# 書き換えるコマンドを止める。.go は Edit / Write で書き換える。
# 理由:
#   - openspec-guard は Edit / Write しか見ないので、シェルで書くと設計の承認をすり抜ける。
#   - シェルでの一括置換は、差分を確かめずに広く書き換えてしまいやすい。
#
# 通すもの: gofmt -w・goimports -w (フォーマッタ)、.go を読むだけのコマンド、
# asagao 以外のリポジトリ (openspec/ が無いところ)。
set -u

input=$(cat)
printf '%s' "$input" | python3 -c '
import json, os, re, subprocess, sys

try:
    d = json.load(sys.stdin)
except Exception:
    sys.exit(0)
cmd = (d.get("tool_input") or {}).get("command", "") or ""
cwd = d.get("cwd") or os.getcwd()

if ".go" not in cmd:
    sys.exit(0)

try:
    top = subprocess.run(["git", "-C", cwd, "rev-parse", "--show-toplevel"],
                         capture_output=True, text=True, timeout=5).stdout.strip()
except Exception:
    top = ""
if not top or not os.path.isdir(os.path.join(top, "openspec")):
    sys.exit(0)

GO = r"[^\s;&|<>]*\.go\b"
patterns = [
    r"\bsed\b[^;&|]*\s-[A-Za-z]*i",                 # sed -i / sed -Ei
    r"\bperl\b[^;&|]*\s-[A-Za-z]*i",                # perl -pi -e
    r"\bruby\b[^;&|]*\s-[A-Za-z]*i",
    r"\bawk\b[^;&|]*-i\s*inplace",
    r">>?\s*" + GO,                                  # > x.go / >> x.go
    r"\btee\b[^;&|]*" + GO,
    r"\b(cp|mv|install)\b[^;&|]*\s" + GO + r"\s*($|[;&|])",
]
hit = any(re.search(p, cmd) for p in patterns)
if not hit and re.search(r"\bpython3?\b|\bnode\b|\bruby\b", cmd):
    # スクリプトで .go に書き込むもの (open(..., "w") / write_text など)
    if re.search(r"write_text|\.write\(|open\([^)]*[\"\x27][wa]\+?[\"\x27]|writeFileSync|File\.write", cmd):
        hit = True
if not hit:
    sys.exit(0)

reason = ("no-shell-go-edit: .go のファイルをシェル (sed -i・リダイレクト・tee・python など) で"
          "書き換えないでください。Edit / Write を使います (設計の承認を確かめるフックが Edit / Write だけを見るためと、"
          "差分を確かめながら直すため)。たくさんの箇所を同じように直すときも、Edit の replace_all を使ってください。"
          "フォーマッタ (gofmt -w) は通ります。")
print(json.dumps({"hookSpecificOutput": {
    "hookEventName": "PreToolUse",
    "permissionDecision": "deny",
    "permissionDecisionReason": reason}}, ensure_ascii=False))
'
exit 0
