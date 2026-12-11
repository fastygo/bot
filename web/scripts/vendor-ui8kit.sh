#!/usr/bin/env sh
# Refresh the vendored UI8Kit tree from a buildytech/chat checkout: web/scripts/vendor-ui8kit.sh /path/to/chat
set -eu
CHAT="${1:?path to a buildytech/chat checkout}"
SRC="$CHAT/registry/svelte/src"
DST="$(dirname "$0")/../ui8kit"
rm -rf "$DST/kit" "$DST/compose" "$DST/utils" "$DST/icons"
cp -r "$SRC/kit" "$SRC/compose" "$SRC/utils" "$SRC/icons" "$DST/"
mkdir -p "$DST/styles" && cp "$SRC/styles/theme.css" "$SRC/styles/kit.css" "$DST/styles/"
echo "vendored from $(git -C "$CHAT" rev-parse --short HEAD); update ui8kit/NOTICE.md"
