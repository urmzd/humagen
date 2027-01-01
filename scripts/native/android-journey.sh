#!/bin/sh
# Drives the Android app on a running emulator or device, in light and in dark,
# and keeps a picture of each screen:
#   scripts/native/android-journey.sh <folder>
# Build it first (gradle :app:assembleDebug :app:assembleDebugAndroidTest), and
# build the server (make build).
set -eu
cd "$(dirname "$0")/../.."
out=$1 pkg=com.withhumagen.app apk=apps/android/app/build/outputs/apk
mkdir -p "$out"
adb install -r -g "$apk/debug/app-debug.apk" >/dev/null
adb install -r -g "$apk/androidTest/debug/app-debug-androidTest.apk" >/dev/null
# The device reaches this computer's loopback as its own.
for port in 8181 8191 8192; do adb reverse "tcp:$port" "tcp:$port" >/dev/null; done
failed=0
for look in light dark; do
  # A fresh server each time: the journey answers what the last one left waiting.
  node scripts/native/serve.mjs >"$out/server-$look.log" 2>&1 & one=$!
  PORT=8191 node scripts/native/serve.mjs --sign-in >"$out/sign-in-$look.log" 2>&1 & two=$!
  for _ in $(seq 60); do
    grep -q "native: ready" "$out/server-$look.log" && grep -q "native: ready" "$out/sign-in-$look.log" && break
    sleep 1
  done
  adb shell cmd uimode night "$([ $look = dark ] && echo yes || echo no)" >/dev/null
  adb shell am instrument -w -e look "$look" "$pkg.test/androidx.test.runner.AndroidJUnitRunner" | tee "$out/journey-$look.log"
  grep -q "^OK (" "$out/journey-$look.log" || failed=1
  kill $one $two
  wait $one $two 2>/dev/null || true
done
adb pull "/sdcard/Android/data/$pkg/files/screens/." "$out" >/dev/null || failed=1
exit $failed
