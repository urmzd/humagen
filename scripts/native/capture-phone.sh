#!/bin/sh
# Keeps pictures of the iPhone app on a booted simulator, light and dark:
#   scripts/native/capture-phone.sh <Humagen.app> <folder> [simulator]
# It reads the server scripts/native/serve.mjs runs, or HUMAGEN_URL.
set -eu
app=$1 out=$2 device=${3:-booted} url=${HUMAGEN_URL:-http://127.0.0.1:8181} id=com.withhumagen.app
mkdir -p "$out"
xcrun simctl install "$device" "$app"
session() {
  curl -fs "$url/api/v1/sessions?roots=true&mine=true" |
    node -e 'const d=JSON.parse(require("fs").readFileSync(0));console.log(d.sessions.find(s=>s.status===process.argv[1]).id)' "$1"
}
# The first start after an install is slow in a simulator.
xcrun simctl launch "$device" "$id" -server "$url" >/dev/null
sleep 8
for look in light dark; do
  xcrun simctl ui "$device" appearance "$look"
  for screen in home alerts waiting done failed; do
    case $screen in
      home) link=humagen://new ;;
      alerts) link=humagen://alerts ;;
      *) link=humagen://session/$(session "$screen") ;;
    esac
    xcrun simctl launch --terminate-running-process "$device" "$id" -server "$url" -place "$link" >/dev/null
    sleep 4
    xcrun simctl io "$device" screenshot "$out/$screen-$look.png" >/dev/null 2>&1
  done
done
xcrun simctl terminate "$device" "$id"
