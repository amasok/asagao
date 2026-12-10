#!/usr/bin/env python3
"""Generate a human-readable index of current specs from openspec/specs/**/spec.md.

Usage:
    python3 gen_spec_index.py [repo_root] [output_path]
Defaults: repo_root=.  output_path=openspec/SPEC-INDEX.md

Extracts, per capability: title, ## Purpose (verbatim), and ### Requirement: headings.
No prose is invented, so the index cannot drift from specs/ in content --
only in freshness, which CI can check with `git diff --exit-code` after regenerating.
"""
import re
import sys
from pathlib import Path


def parse(spec: Path) -> dict:
    text = spec.read_text(encoding="utf-8")
    title = next((m.group(1).strip() for m in map(
        lambda l: re.match(r"#\s+(.+)", l), text.splitlines()) if m), spec.parent.name)
    purpose = ""
    m = re.search(r"^##\s+Purpose\s*$\n(.*?)(?=^##\s|\Z)", text, re.M | re.S)
    if m:
        purpose = " ".join(l.strip() for l in m.group(1).strip().splitlines() if l.strip())
    requirements = re.findall(r"^###\s+Requirement:\s*(.+)$", text, re.M)
    return {"title": title, "purpose": purpose, "requirements": [r.strip() for r in requirements]}


def main() -> int:
    root = Path(sys.argv[1] if len(sys.argv) > 1 else ".").resolve()
    out = Path(sys.argv[2]) if len(sys.argv) > 2 else root / "openspec" / "SPEC-INDEX.md"
    specs_dir = root / "openspec" / "specs"
    specs = sorted(specs_dir.rglob("spec.md"))
    if not specs:
        print(f"no spec.md under {specs_dir}", file=sys.stderr)
        return 1

    lines = [
        "<!-- GENERATED from openspec/specs/ by gen_spec_index.py. Do not edit by hand. -->",
        "",
        "# 現在仕様インデックス",
        "",
        "正は `openspec/specs/`。ここは「今どうなってるか」を一望するための目次。",
        "",
        "| 領域 | 概要 | 要件数 |",
        "|---|---|---|",
    ]
    sections = []
    for spec in specs:
        rel = spec.relative_to(root / "openspec")
        cap = spec.parent.relative_to(specs_dir)
        info = parse(spec)
        purpose_short = info["purpose"][:80] + ("…" if len(info["purpose"]) > 80 else "")
        lines.append(f"| [{cap}]({rel}) | {purpose_short} | {len(info['requirements'])} |")
        sections += ["", f"## {cap} — {info['title']}", "", info["purpose"] or "_(Purpose 未記入)_", ""]
        sections += [f"- {r}" for r in info["requirements"]] or ["- _(要件なし)_"]
        sections += ["", f"詳細: [{rel}]({rel})"]

    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text("\n".join(lines + sections) + "\n", encoding="utf-8")
    print(f"wrote {out} ({len(specs)} capabilities)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
