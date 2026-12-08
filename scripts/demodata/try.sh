#!/usr/bin/env bash
# Opens the TUI on a store of made-up data (scripts/demodata), in a temporary directory that
# is removed when the TUI quits, so that no real store, setting or token is read or shown.
# Use it to look around, or to take a screenshot by hand (for an article: -article).
# ASAGAO_DEMO_LANG=en shows the English screens on the English data.
#
#	scripts/demodata/try.sh            # the data of docs/images
#	scripts/demodata/try.sh -article   # My Tasks starts with a task with a question and a local note
#	ASAGAO_DEMO_LANG=en scripts/demodata/try.sh
set -euo pipefail
cd "$(dirname "$0")/../.."
# shellcheck source=scripts/demodata/env.sh
source scripts/demodata/env.sh "$@"
HOME="$ASAGAO_DEMO_DIR/home" asagao --offline
