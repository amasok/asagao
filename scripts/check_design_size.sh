#!/usr/bin/env bash
# check_design_size.sh: openspec/changes の下 (archive を除く) の design.md と design-*.md が
# 25KB (25600 バイト) を超えていたら失敗する。
#
# 大きな design.md は、読む担当ごとに丸ごと読まれ、ツールの出力の上限も超える。超えるなら、
# 段階ごとのファイル (design-<段階>.md) に分ける。npm run spec:validate から一緒に動く。
#
#   scripts/check_design_size.sh [<リポジトリの top>]
set -euo pipefail

root=${1:-$(git rev-parse --show-toplevel)}
limit=${DESIGN_SIZE_LIMIT:-25600}
dir="$root/openspec/changes"
[ -d "$dir" ] || exit 0

bad=0
# -path にはグロブとして渡るので、パスに [ や * があっても効くよう、changes の中から相対で探す。
cd "$dir"
while IFS= read -r -d '' f; do
	size=$(wc -c <"$f" | tr -d ' ')
	if [ "$size" -gt "$limit" ]; then
		echo "design-size: openspec/changes/${f#./} は ${size} バイトで、上限の ${limit} バイトを超えています。段階ごとのファイル (design-<段階>.md) に分けてください。" >&2
		bad=1
	fi
done < <(find . -path ./archive -prune -o -type f \( -name design.md -o -name 'design-*.md' \) -print0)
exit "$bad"
