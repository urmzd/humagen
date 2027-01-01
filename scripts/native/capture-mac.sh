#!/bin/sh
# Draws the Mac app's windows to pictures, light and dark, from a debug build:
#   scripts/native/capture-mac.sh <Humagen.app> <folder> [link]
# It reads the server scripts/native/serve.mjs runs, or HUMAGEN_URL.
set -eu
app=$1 out=$2 link=${3:-humagen://new}
folder=$("$app/Contents/MacOS/Humagen" -server "${HUMAGEN_URL:-http://127.0.0.1:8181}" -capture all -place "$link" 2>/dev/null | tail -1)
[ -d "$folder" ] || { echo "the app drew nothing" >&2; exit 1; }
mkdir -p "$out"
for name in main menu account; do
  for look in light dark; do
    cp "$folder/$name-$look.png" "$out/" || { echo "the app did not draw $name in $look: the system draws no window while the screen is locked" >&2; exit 1; }
  done
done
