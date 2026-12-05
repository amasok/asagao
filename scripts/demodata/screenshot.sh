#!/usr/bin/env bash
# Takes the screenshots in docs/images (tui.png, tui-*.png) and the GIF of the README
# (demo.gif): the TUI on a store of made-up data (scripts/demodata), in a temporary
# directory, so that no real store, setting or token is read or shown.
#
#	brew install vhs && brew install --cask font-udev-gothic
#	scripts/demodata/screenshot.sh
set -euo pipefail
cd "$(dirname "$0")/../.."
# shellcheck source=scripts/demodata/env.sh
source scripts/demodata/env.sh
# asagao in the recordings reads only the temporary directories (the tapes set HOME too).
vhs scripts/demodata/screenshot.tape
# The GIF starts from a new store, not from what the screenshots changed.
rm -rf "$ASAGAO_DEMO_DIR/data" "$ASAGAO_DEMO_DIR/config" "$ASAGAO_DEMO_DIR/cache" "$ASAGAO_DEMO_DIR/home"
go run ./scripts/demodata -db "$ASAGAO_DEMO_DIR/data/asagao/store.db"
mkdir -p "$ASAGAO_DEMO_DIR/config" "$ASAGAO_DEMO_DIR/cache" "$ASAGAO_DEMO_DIR/home"
vhs scripts/demodata/demo.tape
echo "docs/images/demo.gif: $(du -h docs/images/demo.gif | cut -f1) (keep it under 2MB)"
