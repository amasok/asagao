# shellcheck shell=bash
# Sourced (from the root of the repository) by screenshot.sh and try.sh: makes a temporary
# directory with asagao built from this tree and a new store of made-up data
# (scripts/demodata, given the arguments, e.g. -article), and points asagao at it through
# XDG_*, so that no real store, setting or token is read or shown. The directory is
# removed when the script exits. HOME is not changed here (go build uses it): run asagao
# with HOME="$ASAGAO_DEMO_DIR/home".
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
go build -o "$dir/bin/asagao" ./cmd/asagao
go run ./scripts/demodata -db "$dir/data/asagao/store.db" "$@"
mkdir -p "$dir/config" "$dir/cache" "$dir/home"
export ASAGAO_DEMO_DIR=$dir
# The screenshots and the recording are of the Japanese screens, whatever the locale.
export ASAGAO_LANG=ja
export PATH="$dir/bin:$PATH" XDG_DATA_HOME="$dir/data" XDG_CONFIG_HOME="$dir/config" XDG_CACHE_HOME="$dir/cache"
