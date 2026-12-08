# shellcheck shell=bash
# Sourced (from the root of the repository) by screenshot.sh and try.sh: makes a temporary
# directory with asagao built from this tree and a new store of made-up data
# (scripts/demodata, given the arguments, e.g. -article), and points asagao at it through
# XDG_*, so that no real store, setting or token is read or shown. The directory is
# removed when the script exits. HOME is not changed here (go build uses it): run asagao
# with HOME="$ASAGAO_DEMO_DIR/home".
#
# ASAGAO_DEMO_LANG (ja, the default, or en) is the language of the screens and of the data.
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
demo_lang=${ASAGAO_DEMO_LANG:-ja}
case $demo_lang in
ja | en) ;;
*)
	echo "ASAGAO_DEMO_LANG must be ja or en, not $demo_lang" >&2
	exit 2
	;;
esac
for a in "$@"; do
	case $a in
	-lang | -lang=* | --lang | --lang=*)
		echo "give the language with ASAGAO_DEMO_LANG=$demo_lang, not $a (the screens follow it too)" >&2
		exit 2
		;;
	esac
done
go build -o "$dir/bin/asagao" ./cmd/asagao
go run ./scripts/demodata -db "$dir/data/asagao/store.db" -lang "$demo_lang" "$@"
mkdir -p "$dir/config" "$dir/cache" "$dir/home"
export ASAGAO_DEMO_DIR=$dir
# The screens are in ASAGAO_DEMO_LANG, whatever the locale.
export ASAGAO_LANG=$demo_lang
export PATH="$dir/bin:$PATH" XDG_DATA_HOME="$dir/data" XDG_CONFIG_HOME="$dir/config" XDG_CACHE_HOME="$dir/cache"
