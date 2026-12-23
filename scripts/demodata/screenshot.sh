#!/usr/bin/env bash
# Takes the screenshots in docs/images (tui.png, tui-*.png) and the GIF of the README
# (demo.gif): the TUI on a store of made-up data (scripts/demodata), in a temporary
# directory, so that no real store, setting or token is read or shown.
#
# The Japanese screens go to docs/images (README.ja.md, docs/*.md), the English ones, on
# the English data (-lang en), to docs/images/en (README.md, docs/en/*.md).
#
#	brew install vhs && brew install --cask font-udev-gothic
#	scripts/demodata/screenshot.sh          # both
#	scripts/demodata/screenshot.sh en       # English only (ja: Japanese only)
#	scripts/demodata/screenshot.sh ask      # only the window of @ (ask en, ask ja: in one language)
set -euo pipefail
cd "$(dirname "$0")/../.."

# tape writes the tape $1 for the language $2 to $3: for en, into docs/images/en, typing
# the English of what the Japanese tape types.
tape() {
	if [ "$2" = ja ]; then
		cp "$1" "$3"
		return
	fi
	sed -e 's#"docs/images/#"docs/images/en/#' \
		-e 's/公開前にリンク切れを確かめる @kenta 明日 #急ぎ/Check for broken links before launch @kenta tomorrow #Urgent/' \
		-e 's/余白の数値を確かめる/Check the spacing values/' \
		-e 's/共有する前に B 案の余白を見直す/Look at the spacing of option B again before sharing/' \
		"$1" >"$3"
	# Anything Japanese still typed would be typed into the English screens.
	if LC_ALL=C grep -n '^Type .*[^ -~]' "$3" >&2; then
		echo "$1: a Japanese Type is left for en (add its English above)" >&2
		exit 1
	fi
}

# fresh starts from a new store and no settings, not from what the tapes before changed.
fresh() {
	rm -rf "${ASAGAO_DEMO_DIR:?}/data" "${ASAGAO_DEMO_DIR:?}/config" "${ASAGAO_DEMO_DIR:?}/cache" "${ASAGAO_DEMO_DIR:?}/home"
	go run ./scripts/demodata -db "$ASAGAO_DEMO_DIR/data/asagao/store.db" -lang "$1"
	mkdir -p "${ASAGAO_DEMO_DIR:?}/config" "${ASAGAO_DEMO_DIR:?}/cache" "${ASAGAO_DEMO_DIR:?}/home"
}

# agent_settings writes [agent], which the window of @ needs (the tapes ask nothing).
agent_settings() {
	mkdir -p "$ASAGAO_DEMO_DIR/config/asagao"
	printf '[agent]\ncommand = ["claude"]\n' >"$ASAGAO_DEMO_DIR/config/asagao/config.toml"
}

shoot() {
	local lang=$1
	(
		export ASAGAO_DEMO_LANG=$lang
		set -- # env.sh passes its arguments on to demodata
		# shellcheck source=scripts/demodata/env.sh
		source scripts/demodata/env.sh
		[ "$lang" = ja ] || mkdir -p docs/images/en
		agent_settings
		tape scripts/demodata/ask.tape "$lang" "$ASAGAO_DEMO_DIR/ask.tape"
		tape scripts/demodata/screenshot.tape "$lang" "$ASAGAO_DEMO_DIR/screenshot.tape"
		tape scripts/demodata/demo.tape "$lang" "$ASAGAO_DEMO_DIR/demo.tape"
		# asagao in the recordings reads only the temporary directories (the tapes set HOME too).
		if [ -z "$only_ask" ]; then
			vhs "$ASAGAO_DEMO_DIR/screenshot.tape"
			fresh "$lang"
			agent_settings
		fi
		# An agent watches while the window of @ is taken (it ends by itself).
		go run ./scripts/demodata -db "$ASAGAO_DEMO_DIR/data/asagao/store.db" -watch 40s &
		sleep 5
		vhs "$ASAGAO_DEMO_DIR/ask.tape"
		wait
		[ -z "$only_ask" ] || exit 0
		fresh "$lang"
		vhs "$ASAGAO_DEMO_DIR/demo.tape"
		gif=docs/images/demo.gif
		[ "$lang" = ja ] || gif=docs/images/en/demo.gif
		echo "$gif: $(du -h "$gif" | cut -f1) (keep it under 2MB)"
	)
}

only_ask=
if [ "${1:-}" = ask ]; then
	only_ask=1
	shift
fi
langs=("$@")
[ ${#langs[@]} -gt 0 ] || langs=(ja en)
for lang in "${langs[@]}"; do
	case $lang in
	ja | en) shoot "$lang" ;;
	*)
		echo "usage: $0 [ask] [ja|en]..." >&2
		exit 2
		;;
	esac
done
