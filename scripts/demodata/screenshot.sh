#!/usr/bin/env bash
# Takes the screenshots in docs/images (tui.png, tui-*.png): the TUI on a store of made-up data (scripts/demodata), in a
# temporary directory, so that no real store, setting or token is read or shown.
#
#	brew install vhs && brew install --cask font-udev-gothic
#	scripts/demodata/screenshot.sh
set -euo pipefail
cd "$(dirname "$0")/../.."
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
go build -o "$dir/bin/asagao" ./cmd/asagao
go run ./scripts/demodata -db "$dir/data/asagao/store.db"
mkdir -p "$dir/config" "$dir/cache" "$dir/home"
export ASAGAO_DEMO_DIR=$dir
# asagao in the recording reads only the temporary directories (the tape sets HOME too).
PATH="$dir/bin:$PATH" XDG_DATA_HOME="$dir/data" XDG_CONFIG_HOME="$dir/config" \
	XDG_CACHE_HOME="$dir/cache" vhs scripts/demodata/screenshot.tape
