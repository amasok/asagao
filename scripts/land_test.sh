#!/usr/bin/env bash
set -euo pipefail

script_dir=$(cd "$(dirname "$0")" && pwd)
land_sh="$script_dir/land.sh"

tmpdir=$(mktemp -d)
trap 'rm -rf "$tmpdir"' EXIT

git init --bare -q "$tmpdir/remote.git"
git init -q "$tmpdir/repo"
git -C "$tmpdir/repo" checkout -q -b main
git -C "$tmpdir/repo" config user.name "Test User"
git -C "$tmpdir/repo" config user.email "test@example.com"

mkdir -p "$tmpdir/repo/scripts"
cp "$land_sh" "$tmpdir/repo/scripts/land.sh"
chmod +x "$tmpdir/repo/scripts/land.sh"
printf 'init\n' > "$tmpdir/repo/README.md"
git -C "$tmpdir/repo" add README.md scripts/land.sh
git -C "$tmpdir/repo" commit -q -m "init"
git -C "$tmpdir/repo" remote add origin "$tmpdir/remote.git"
git -C "$tmpdir/repo" push -q -u origin main

printf 'PR body\n' > "$tmpdir/body.md"

mkdir -p "$tmpdir/bin"
cat > "$tmpdir/bin/gh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

if [ "${1:-}" = "pr" ] && [ "${2:-}" = "create" ]; then
	echo "https://example.com/pr/1"
	exit 0
fi

if [ "${1:-}" = "pr" ] && [ "${2:-}" = "list" ]; then
	# --jq は本物の gh と同じように、jq -r で当てる。
	expr="."
	prev=""
	for arg in "$@"; do
		[ "$prev" = "--jq" ] && expr=$arg
		prev=$arg
	done
	case "${MOCK_GH_CASE:-}" in
	status)
		cat <<'JSON' | jq -r "$expr"
[{"number":7,"title":"Add a","headRefName":"pr-a","statusCheckRollup":[{"conclusion":"SUCCESS"},{"conclusion":"FAILURE"}]},
 {"number":8,"title":"Add b","headRefName":"pr-b","statusCheckRollup":[{"conclusion":"SUCCESS"},{"conclusion":"","status":"IN_PROGRESS"}]},
 {"number":9,"title":"Add c","headRefName":"pr-c","statusCheckRollup":[{"conclusion":"SUCCESS"},{"state":"SUCCESS"}]},
 {"number":10,"title":"Docs","headRefName":"pr-d","statusCheckRollup":[]}]
JSON
		exit 0
		;;
	status_ctrl)
		cat <<'JSON' | jq -r "$expr"
[{"number":11,"title":"Evil\u001b]0;pwn\u0007 title\u001b[31m red\u009b2J end\u007f\u202e\u2066","headRefName":"pr-e","statusCheckRollup":[]}]
JSON
		exit 0
		;;
	status_empty)
		echo '[]' | jq -r "$expr"
		exit 0
		;;
	esac
	echo "gh: offline" >&2
	exit 1
fi

if [ "${1:-}" = "pr" ] && [ "${2:-}" = "checks" ]; then
	watch=0
	for arg in "$@"; do
		if [ "$arg" = "--watch" ]; then
			watch=1
		fi
	done

	case "${MOCK_GH_CASE:-}" in
	doc_only)
		if [ "$watch" -eq 1 ]; then
			echo "unexpected --watch call in doc_only" >&2
			exit 1
		fi
		echo "no checks reported on the 'doc-branch' branch" >&2
		exit 1
		;;
	ci_pass)
		if [ "$watch" -eq 1 ]; then
			exit 0
		fi
		printf 'lint\tpass\t5s\thttps://example.com/1\n'
		printf 'test\tpending\t0s\thttps://example.com/2\n'
		exit 0
		;;
	ci_fail)
		if [ "$watch" -eq 1 ]; then
			exit 1
		fi
		printf 'lint\tpass\t5s\thttps://example.com/1\n'
		printf 'test\tfail\t12s\thttps://example.com/2\n'
		exit 1
		;;
	delayed_check)
		if [ "$watch" -eq 1 ]; then
			exit 0
		fi
		count_file="$MOCK_GH_STATE_DIR/count"
		count=0
		if [ -f "$count_file" ]; then
			count=$(cat "$count_file")
		fi
		count=$((count + 1))
		echo "$count" > "$count_file"
		if [ "$count" -eq 1 ]; then
			echo "no checks reported on the 'delayed-branch' branch" >&2
			exit 1
		fi
		printf 'test\tpending\t0s\thttps://example.com/3\n'
		exit 0
		;;
	*)
		echo "unknown MOCK_GH_CASE: ${MOCK_GH_CASE:-}" >&2
		exit 2
		;;
	esac
fi

echo "unexpected gh command: $*" >&2
exit 2
EOF
chmod +x "$tmpdir/bin/gh"

# go は偽物にする (merge の check は、このテストでは確かめない)。
printf '#!/usr/bin/env bash\nexit 0\n' >"$tmpdir/bin/go"
chmod +x "$tmpdir/bin/go"

# git は本物を呼び、push の引数だけを書き残す。
real_git=$(command -v git)
cat >"$tmpdir/bin/git" <<EOF
#!/usr/bin/env bash
case " \$* " in *" push "*) printf '%s\n' "\$*" >>"$tmpdir/git-push.log" ;; esac
exec "$real_git" "\$@"
EOF
chmod +x "$tmpdir/bin/git"

fail() {
	printf 'FAIL: %b\n' "$*" >&2
	exit 1
}

assert_contains() {
	local haystack="$1" needle="$2" label="$3"
	if [[ "$haystack" != *"$needle"* ]]; then
		fail "$label: expected output to contain '$needle', got:\n$haystack"
	fi
}

assert_not_contains() {
	local haystack="$1" needle="$2" label="$3"
	if [[ "$haystack" == *"$needle"* ]]; then
		fail "$label: expected output NOT to contain '$needle', got:\n$haystack"
	fi
}

run_case() {
	local case_name="$1" branch="$2"
	local state_dir="$tmpdir/state-$case_name"
	mkdir -p "$state_dir"
	local out_file="$tmpdir/out-$case_name.log"
	local status=0
	(
		cd "$tmpdir/repo"
		PATH="$tmpdir/bin:$PATH" \
		MOCK_GH_CASE="$case_name" \
		MOCK_GH_STATE_DIR="$state_dir" \
		LAND_PR_INITIAL_WAIT=0 \
		LAND_PR_RECHECK_WAIT=0 \
		bash "$tmpdir/repo/scripts/land.sh" pr "$branch" "Test PR ($case_name)" "$tmpdir/body.md"
	) >"$out_file" 2>&1 || status=$?
	RUN_STATUS=$status
	RUN_OUTPUT=$(cat "$out_file")
}

# Case 1: 文書のみ PR
run_case "doc_only" "doc-branch"
[ "$RUN_STATUS" -eq 0 ] || fail "Case 1 (doc_only): expected exit 0, got $RUN_STATUS\n$RUN_OUTPUT"
assert_contains "$RUN_OUTPUT" "CI: none (文書だけの変更)" "Case 1 (doc_only)"

# Case 2: 通常 PR で CI 成功
run_case "ci_pass" "pass-branch"
[ "$RUN_STATUS" -eq 0 ] || fail "Case 2 (ci_pass): expected exit 0, got $RUN_STATUS\n$RUN_OUTPUT"
assert_contains "$RUN_OUTPUT" "CI: pass" "Case 2 (ci_pass)"

# Case 3: CI 失敗
run_case "ci_fail" "fail-branch"
[ "$RUN_STATUS" -eq 1 ] || fail "Case 3 (ci_fail): expected exit 1, got $RUN_STATUS\n$RUN_OUTPUT"
assert_contains "$RUN_OUTPUT" "test	fail" "Case 3 (ci_fail)"
assert_contains "$RUN_OUTPUT" "land: CI が失敗しました" "Case 3 (ci_fail)"
assert_not_contains "$RUN_OUTPUT" "CI: pass" "Case 3 (ci_fail)"

# Case 4: チェック登録遅延
run_case "delayed_check" "delayed-branch"
[ "$RUN_STATUS" -eq 0 ] || fail "Case 4 (delayed_check): expected exit 0, got $RUN_STATUS\n$RUN_OUTPUT"
assert_contains "$RUN_OUTPUT" "CI: pass" "Case 4 (delayed_check)"

push_log=$(cat "$tmpdir/git-push.log")
assert_contains "$push_log" "http.postBuffer=157286400" "pr の push"

run_land() { # run_land <env...> -- <args...>: repo で land.sh を動かし、RUN_STATUS と RUN_OUTPUT に入れる
	local envs=()
	while [ "$1" != -- ]; do envs+=("$1"); shift; done
	shift
	local status=0
	RUN_OUTPUT=$(cd "$tmpdir/repo" && env PATH="$tmpdir/bin:$PATH" ${envs[@]+"${envs[@]}"} \
		bash "$tmpdir/repo/scripts/land.sh" "$@" 2>&1) || status=$?
	RUN_STATUS=$status
}

commit_on() { # commit_on <worktree> <file>
	printf '%s\n' "$2" >"$1/$2"
	git -C "$1" add "$2"
	git -C "$1" commit -q -m "add $2"
}

# Case 5: worktree のパスがブランチ名と違っても、取り込んだあとに片付ける。既定の trailer を付ける。
git -C "$tmpdir/repo" worktree add -q "$tmpdir/repo/.worktrees/other-name" -b feat-x
commit_on "$tmpdir/repo/.worktrees/other-name" x.txt
run_land LAND_TRAILERS= -- merge feat-x
[ "$RUN_STATUS" -eq 0 ] || fail "Case 5 (merge): expected exit 0, got $RUN_STATUS\n$RUN_OUTPUT"
[ ! -d "$tmpdir/repo/.worktrees/other-name" ] || fail "Case 5 (merge): worktree が残った"
if git -C "$tmpdir/repo" rev-parse -q --verify refs/heads/feat-x >/dev/null; then fail "Case 5 (merge): ブランチが残った"; fi
msg=$(git -C "$tmpdir/repo" log -1 --format=%B)
assert_contains "$msg" "Merge branch 'feat-x'" "Case 5 (merge)"
assert_contains "$msg" "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" "Case 5 (既定の trailer)"
assert_contains "$RUN_OUTPUT" "LAND_TRAILERS が空なので" "Case 5 (既定の trailer の知らせ)"

# Case 6: LAND_TRAILERS を渡したら、そちらを付ける。worktree の無いブランチも取り込める。
git -C "$tmpdir/repo" branch feat-y
git -C "$tmpdir/repo" worktree add -q "$tmpdir/wt-y" feat-y
commit_on "$tmpdir/wt-y" y.txt
git -C "$tmpdir/repo" worktree remove "$tmpdir/wt-y"
run_land "LAND_TRAILERS=Co-Authored-By: Someone <someone@example.com>" -- merge feat-y
[ "$RUN_STATUS" -eq 0 ] || fail "Case 6 (merge): expected exit 0, got $RUN_STATUS\n$RUN_OUTPUT"
msg=$(git -C "$tmpdir/repo" log -1 --format=%B)
assert_contains "$msg" "Co-Authored-By: Someone <someone@example.com>" "Case 6 (LAND_TRAILERS)"
assert_not_contains "$msg" "Claude Opus" "Case 6 (LAND_TRAILERS)"

# Case 7: 名前の違う worktree に未コミットの変更があれば、取り込まずに止まる。
git -C "$tmpdir/repo" worktree add -q "$tmpdir/repo/.worktrees/elsewhere" -b feat-z
commit_on "$tmpdir/repo/.worktrees/elsewhere" z.txt
printf 'dirty\n' >"$tmpdir/repo/.worktrees/elsewhere/dirty.txt"
before=$(git -C "$tmpdir/repo" rev-parse main)
run_land -- merge feat-z
[ "$RUN_STATUS" -eq 1 ] || fail "Case 7 (dirty): expected exit 1, got $RUN_STATUS\n$RUN_OUTPUT"
assert_contains "$RUN_OUTPUT" "未コミットの変更があります" "Case 7 (dirty)"
[ "$(git -C "$tmpdir/repo" rev-parse main)" = "$before" ] || fail "Case 7 (dirty): main が動いた"
[ -d "$tmpdir/repo/.worktrees/elsewhere" ] || fail "Case 7 (dirty): worktree が消えた"

# Case 7b: lock された worktree は、知らせて止まる (main への取り込みは済んでいる)。
rm "$tmpdir/repo/.worktrees/elsewhere/dirty.txt"
git -C "$tmpdir/repo" worktree lock "$tmpdir/repo/.worktrees/elsewhere"
run_land -- merge feat-z
[ "$RUN_STATUS" -eq 1 ] || fail "Case 7b (locked): expected exit 1, got $RUN_STATUS\n$RUN_OUTPUT"
assert_contains "$RUN_OUTPUT" "片付けられませんでした" "Case 7b (locked)"
git -C "$tmpdir/repo" worktree unlock "$tmpdir/repo/.worktrees/elsewhere"
git -C "$tmpdir/repo" reset -q --hard "$before" # 次の status の数を揃えるため、取り込みを戻す
printf 'dirty\n' >"$tmpdir/repo/.worktrees/elsewhere/dirty.txt"

# Case 8: status は worktree・origin との差・PR と CI をまとめて出す。
run_land MOCK_GH_CASE=status -- status
[ "$RUN_STATUS" -eq 0 ] || fail "Case 8 (status): expected exit 0, got $RUN_STATUS\n$RUN_OUTPUT"
assert_contains "$RUN_OUTPUT" ". [main]" "Case 8 (status)"
assert_contains "$RUN_OUTPUT" ".worktrees/elsewhere [feat-z] +1 未コミットあり" "Case 8 (status)"
assert_contains "$RUN_OUTPUT" "先 4・後 0" "Case 8 (status)"
assert_contains "$RUN_OUTPUT" "#7 [pr-a] Add a CI: fail" "Case 8 (status)"
assert_contains "$RUN_OUTPUT" "#8 [pr-b] Add b CI: pending" "Case 8 (status)"
assert_contains "$RUN_OUTPUT" "#9 [pr-c] Add c CI: pass" "Case 8 (status)"
assert_contains "$RUN_OUTPUT" "#10 [pr-d] Docs CI: none" "Case 8 (status)"

# Case 8b: PR のタイトルの端末の制御文字 (ESC・BEL・C1・DEL) は落として出す (#183)。
run_land MOCK_GH_CASE=status_ctrl -- status
[ "$RUN_STATUS" -eq 0 ] || fail "Case 8b (status ctrl): expected exit 0, got $RUN_STATUS\n$RUN_OUTPUT"
assert_contains "$RUN_OUTPUT" "#11 [pr-e] Evil]0;pwn title[31m red2J end CI: none" "Case 8b (status ctrl)"
if printf '%s' "$RUN_OUTPUT" | LC_ALL=C grep -q $'[\x01-\x08\x0b-\x1f\x7f]\|\xc2[\x80-\x9f]\|\xe2\x80\xae\|\xe2\x81\xa6'; then
	fail "Case 8b (status ctrl): control characters reached the output\n$(printf '%s' "$RUN_OUTPUT" | od -c)"
fi

# Case 9: PR が無いとき・gh が使えないときも、止まらずに出す。
run_land MOCK_GH_CASE=status_empty -- status
[ "$RUN_STATUS" -eq 0 ] || fail "Case 9 (status なし): expected exit 0, got $RUN_STATUS\n$RUN_OUTPUT"
assert_contains "$RUN_OUTPUT" "  なし" "Case 9 (status なし)"
run_land MOCK_GH_CASE=offline -- status
[ "$RUN_STATUS" -eq 0 ] || fail "Case 9 (status offline): expected exit 0, got $RUN_STATUS\n$RUN_OUTPUT"
assert_contains "$RUN_OUTPUT" "gh で取れませんでした" "Case 9 (status offline)"

echo "ok: land_test"
