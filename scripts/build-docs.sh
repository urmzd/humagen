#!/usr/bin/env bash
# Build both guides into one deployment so S3 sync --delete cannot remove the SDK.
set -euo pipefail
cd "$(dirname "$0")/.."
sdk=$(cd "${1:?Pass the path to a humagen-sdk checkout}" && pwd)
zensical build --strict --clean
(cd "$sdk" && zensical build --strict --clean)
test ! -e site/sdk
cp -R "$sdk/site" site/sdk
for asset in zensical.css logo-mark.svg favicon.svg; do
  test -s "site/brand/$asset"
done
grep -Fq 'href="https://docs.withhumagen.com/sdk/"' site/index.html
grep -Fq 'rel="canonical" href="https://docs.withhumagen.com/sdk/"' site/sdk/index.html
test -s site/sdk/architecture/orchestration/index.html
git -C "$sdk" rev-parse HEAD > site/sdk/revision.txt
