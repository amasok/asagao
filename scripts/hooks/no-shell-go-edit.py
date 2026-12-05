#!/usr/bin/env python3
"""no-shell-go-edit の本体。no-shell-go-edit.sh から呼ぶ。

Bash のコマンドのうち、<リポジトリの top>/cmd と <top>/internal の下の .go に
シェル (sed -i・perl -i・リダイレクト・tee・python などの書き込み) で書き込むものだけを止める。
パスは cwd (と、コマンドの中の cd) から解決し、シンボリックリンクもたどる。

通すもの:
  - gofmt -w・goimports -w、git mv・mv・cp、git add・git commit (メッセージの中の .go も)
  - リポジトリの外 (スクラッチパッドなど)、openspec/ の無いリポジトリ
  - cmd/・internal/ の外の .go、.go の文字を含む .md などの書き換え
  - mut-* のブランチの worktree (/mutation スキルの一時の worktree)
"""
import json
import os
import re
import shlex
import subprocess
import sys

GUARDED = ("cmd", "internal")
SEPARATORS = set(";&|()\n")
INTERPRETERS = {"python", "python3", "node", "ruby", "perl", "deno", "bun"}
SCRIPT_WRITE = re.compile(
    r"write_text|write_bytes|\.write\(|open\([^)]*[\"'][wax]b?\+?[\"']"
    r"|writeFileSync|appendFileSync|File\.write|os\.replace|shutil\.(copy|move)"
)
GO_LITERAL = re.compile(r"[\"']([^\"'\n]*\.go)[\"']")

_top_cache = {}


def git_top(path):
    """path を含むリポジトリ (worktree) の top。シンボリックリンクを解決したパス。"""
    d = path
    while d and not os.path.isdir(d):
        parent = os.path.dirname(d)
        if parent == d:
            return None
        d = parent
    if d in _top_cache:
        return _top_cache[d]
    top = None
    try:
        out = subprocess.run(["git", "-C", d, "rev-parse", "--show-toplevel"],
                             capture_output=True, text=True, timeout=5)
        if out.returncode == 0 and out.stdout.strip():
            top = os.path.realpath(out.stdout.strip())
    except Exception:
        top = None
    _top_cache[d] = top
    return top


def watched_top(path):
    """path が openspec を使うリポジトリにあり、mut-* の worktree でなければ、その top。"""
    top = git_top(path)
    if not top or not os.path.isdir(os.path.join(top, "openspec")):
        return None
    try:
        branch = subprocess.run(["git", "-C", top, "branch", "--show-current"],
                                capture_output=True, text=True, timeout=5).stdout.strip()
    except Exception:
        branch = ""
    if branch.startswith("mut-"):
        return None
    return top


def resolve(p, cwd):
    p = os.path.expanduser(os.path.expandvars(p))
    if not os.path.isabs(p):
        p = os.path.join(cwd, p)
    return os.path.realpath(p)


def first_part(path, top):
    rel = os.path.relpath(path, top)
    if rel == "." or rel.startswith(".."):
        return rel
    return rel.split(os.sep)[0]


def guarded_file(p, cwd):
    """p が <top>/cmd か <top>/internal の下の .go (グロブを含む) か。"""
    if not p.endswith(".go"):
        return False
    if "$" in os.path.expandvars(p):
        # 解決できない変数。cmd/・internal/ を含み、cwd が見張るリポジトリなら止める。
        parts = p.split("/")
        return any(x in GUARDED for x in parts[:-1]) and watched_top(cwd) is not None
    path = resolve(p, cwd)
    top = watched_top(path)
    return top is not None and first_part(path, top) in GUARDED


def guarded_area(p, cwd):
    """書き込む先が分からない (xargs・find -exec・ループ) とき、p がその範囲を含むか。"""
    path = resolve(p, cwd)
    if not os.path.exists(path):
        return False
    top = watched_top(path)
    return top is not None and first_part(path, top) in (".",) + GUARDED


def strip_heredocs(cmd):
    """ヒアドキュメントの本文を除く (コミットのメッセージなどを書き込みと見ないため)。"""
    out, pending = [], []
    for line in cmd.split("\n"):
        if pending:
            if line.strip() == pending[0]:
                pending.pop(0)
            continue
        out.append(line)
        for m in re.finditer(r"(?<!<)<<(?!<)-?\s*(['\"]?)([A-Za-z_][A-Za-z0-9_]*)\1", line):
            pending.append(m.group(2))
    return "\n".join(out)


def tokenize(cmd):
    lex = shlex.shlex(cmd, posix=True, punctuation_chars=";&|()<>\n")
    lex.whitespace = " \t\r"
    lex.whitespace_split = True
    return list(lex)


def is_sep(tok):
    return bool(tok) and all(c in SEPARATORS for c in tok)


def is_redirect(tok):
    return ">" in tok and re.fullmatch(r"[<>&|]+", tok) is not None and not tok.startswith("<")


def segments(tokens):
    seg = []
    for t in tokens:
        if is_sep(t):
            if seg:
                yield seg
            seg = []
        else:
            seg.append(t)
    if seg:
        yield seg


def in_place(tool, args):
    if tool in ("sed", "gsed"):
        return any(re.match(r"^-[A-Za-z]*i", a) or a.startswith("--in-place") for a in args)
    if tool in ("perl", "ruby"):
        return any(re.match(r"^-[A-Za-z]*i", a) for a in args)
    if tool in ("awk", "gawk"):
        return any(a in ("-iinplace", "--include=inplace") or
                   (a == "-i" and i + 1 < len(args) and args[i + 1] == "inplace")
                   for i, a in enumerate(args))
    return False


def file_args(tool, args):
    """sed・perl などの引数のうち、ファイルを指すもの (スクリプトの部分を除く)。"""
    files, skip, script_opt = [], False, False
    for a in args:
        if skip:
            skip = False
            continue
        if a.startswith("-"):
            if re.fullmatch(r"-[A-Za-z]*[ef]|--expression|--file", a):
                skip = script_opt = True
            continue
        if a:  # macOS の sed -i '' の空の拡張子は除く
            files.append(a)
    if tool in ("sed", "gsed", "awk", "gawk") and not script_opt and files:
        files = files[1:]  # 最初の引数はスクリプト
    return files


class Hit(Exception):
    """止めると決まった。"""


def guarded_glob(p, cwd):
    """internal/store/* のようなグロブが、cmd/・internal/ の下を指すか。"""
    if not re.search(r"[*?\[]", p) or p.endswith(".go"):
        return False
    d = os.path.dirname(p.split("*")[0].split("?")[0].split("[")[0]) or "."
    path = resolve(d, cwd)
    top = watched_top(path)
    return top is not None and first_part(path, top) in GUARDED


class Scan:
    def __init__(self, root_cmd):
        self.root_cmd = root_cmd  # 一番外のコマンド (.go を含むかを見る)
        self.cwds = []
        self.tokens = []
        self.dynamic = False

    def run(self, cmd, cwd, depth=0):
        """書き込みを見つけたら Hit を投げる。書き込む先が分からなければ dynamic を立てる。"""
        try:
            tokens = tokenize(strip_heredocs(cmd))
        except ValueError:
            if fallback(cmd, cwd):
                raise Hit()
            return
        self.tokens += tokens
        self.cwds.append(cwd)
        here = cwd
        for seg in segments(tokens):
            here = self.segment(seg, here, depth)

    def segment(self, seg, here, depth):
        words = [t for t in seg if re.fullmatch(r"[<>&|]+", t) is None]
        # 先頭の NAME=value を飛ばす。
        i = 0
        while i < len(words) and re.match(r"^[A-Za-z_][A-Za-z0-9_]*=", words[i]):
            i += 1
        head = os.path.basename(words[i]) if i < len(words) else ""
        if head in ("cd", "pushd") and i + 1 < len(words) and words[i + 1] != "-":
            here = resolve(words[i + 1], here)
            self.cwds.append(here)
            return here

        # リダイレクト: > x.go・>> x.go・&> x.go
        for j, t in enumerate(seg):
            if is_redirect(t) and j + 1 < len(seg):
                target = seg[j + 1]
                if target.endswith(".go") and guarded_file(target, here):
                    raise Hit()
                if "$" in target and (target.endswith(".go") or ".go" in self.root_cmd):
                    self.dynamic = True

        names = [os.path.basename(w) for w in words]
        for k, name in enumerate(names):
            args = words[k + 1:]
            if name == "tee":
                if any(a.endswith(".go") and not a.startswith("-") and guarded_file(a, here) for a in args):
                    raise Hit()
            elif name in ("sed", "gsed", "perl", "ruby", "awk", "gawk") and in_place(name, args):
                files = file_args(name, args)
                if any(guarded_file(a, here) or guarded_glob(a, here) for a in files):
                    raise Hit()
                if "{}" in args or "xargs" in names[:k] or any("$" in a for a in files):
                    self.dynamic = True
                break
            elif depth < 2 and name in ("sh", "bash", "zsh", "dash") and "-c" in args:
                # sh -c '...' の中身も、同じように見る。
                c = args.index("-c")
                if c + 1 < len(args):
                    self.run(args[c + 1], here, depth + 1)
                    if re.search(r"\$[1-9@*]|\{\}", args[c + 1]) or "{}" in args:
                        self.dynamic = True
                break
            elif depth < 2 and name == "eval":
                self.run(" ".join(args), here, depth + 1)
                break
        return here


def decide(cmd, cwd):
    """止める (True) か、通す (False)。"""
    scan = Scan(cmd)
    try:
        scan.run(cmd, cwd)
    except Hit:
        return True
    tokens, cwds, dynamic = scan.tokens, scan.cwds or [cwd], scan.dynamic

    # スクリプト (python -c・ヒアドキュメントなど) での書き込み。
    if any(os.path.basename(t) in INTERPRETERS for t in tokens) and SCRIPT_WRITE.search(cmd):
        lits = GO_LITERAL.findall(cmd)
        for lit in lits:
            if any(guarded_file(lit, c) for c in cwds):
                return True
        if any(lit == ".go" or lit.endswith("*.go") for lit in lits):
            dynamic = True

    if dynamic:
        paths = [t for t in tokens if not t.startswith("-") and not is_sep(t)]
        hits = [p for c in cwds for p in paths if p and os.path.exists(resolve(p, c))]
        if any(guarded_area(p, c) for c in cwds for p in hits):
            return True
        if not hits and any(guarded_area(".", c) for c in cwds):
            return True
    return False


def fallback(cmd, cwd):
    """クォートが閉じていないなど、分けられないコマンド。.go らしい語をすべて見る。"""
    writes = re.search(r"\b(sed|perl|ruby)\b[^;&|]*\s-[A-Za-z]*i|>|\btee\b", cmd) or \
        (re.search(r"\b(python3?|node|ruby|perl)\b", cmd) and SCRIPT_WRITE.search(cmd))
    if not writes:
        return False
    return any(guarded_file(p, cwd) for p in re.findall(r"[^\s'\"<>;&|()]+\.go\b", cmd))


REASON = (
    "no-shell-go-edit: cmd/・internal/ の .go を、シェル (sed -i・リダイレクト・tee・python など) で"
    "書き換えないでください。既にあるファイルは Edit、新しいファイルは Write、名前の変更は git mv を使います "
    "(設計の承認を確かめるフックが Edit / Write だけを見るためと、差分を確かめながら直すため)。"
    "たくさんの箇所を同じように直すときは、Edit の replace_all を使ってください。"
    "フォーマッタ (gofmt -w)・git mv・リポジトリの外 (スクラッチパッドなど) への書き込みは通ります。"
)


def main():
    try:
        d = json.load(sys.stdin)
    except Exception:
        return
    cmd = (d.get("tool_input") or {}).get("command", "") or ""
    # .go の文字が無くても、その場で書き換える道具 (xargs sed -i など) と sh -c・eval は見る。
    if ".go" not in cmd and not re.search(r"\b(sed|gsed|perl|ruby|awk|gawk|sh|bash|zsh|dash|eval)\b", cmd):
        return
    try:
        cwd = os.path.realpath(d.get("cwd") or os.getcwd())
        hit = decide(cmd, cwd)
    except Exception:
        # 思わぬ入力で落ちたときは、通さずに正規表現だけで決める。
        try:
            hit = fallback(cmd, d.get("cwd") or os.getcwd())
        except Exception:
            hit = True
    if not hit:
        return
    print(json.dumps({"hookSpecificOutput": {
        "hookEventName": "PreToolUse",
        "permissionDecision": "deny",
        "permissionDecisionReason": REASON}}, ensure_ascii=False))


if __name__ == "__main__":
    main()
