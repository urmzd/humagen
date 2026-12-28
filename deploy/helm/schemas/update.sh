#!/usr/bin/env sh
# Fetches the Kubernetes schemas check.sh validates the chart with, so that the
# check itself needs no download. Each file is an exact copy.
#
#   deploy/helm/schemas/update.sh                    # the files here again, at $commit
#   deploy/helm/schemas/update.sh cronjob-batch-v1   # those, and one for a new kind
#
# A file is named <kind>-<API group's first word>-<version>, or <kind>-<version>
# in the core group. To follow a newer Kubernetes, change commit and run it.
set -eu

commit=d1c4696e4196b30341bd6831f1eaead0585ce936
from=https://raw.githubusercontent.com/yannh/kubernetes-json-schema/$commit

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fetch() {
	curl -fsS --retry 5 -o "$work/$1" "$from/$2"
}

fetch LICENSE LICENSE
for file in "$here"/*.json; do
	[ -e "$file" ] || continue
	set -- "$@" "$(basename "$file" .json)"
done
for name in "$@"; do
	fetch "$name.json" "master-standalone-strict/$name.json"
done

# Nothing here changes unless every download worked.
mv "$work"/* "$here"/
