#!/bin/sh
# Says whether a change breaks a program built on the humagen package, and
# holds a breaking change to its two conditions.
#
#   scripts/public-face-breaking.sh <base-ref> [<title>]
#
# api/public-face.txt records what such a program builds against
# (docs/reference/extending.md). A line that is in <base-ref> and not in the
# working tree is a name, a method or a field that program can no longer use:
# a breaking change. An interface's first line counts its methods, so a
# method added to an interface the program implements reads as a removed
# line too.
#
# A breaking change passes only when both hold:
#   1. <title> is a breaking conventional commit: "feat(scope)!: ...". The
#      repository squashes a pull request to its title, and the release
#      reads that title.
#   2. docs/guides/upgrading.md changed, to say what the program's author does.
#
# Exit 0: nothing breaks, or the breaking change meets both. Exit 1: it does
# not, and the removed lines are printed.
set -eu

ref=${1:?usage: scripts/public-face-breaking.sh <base-ref> [<title>]}
title=${2:-}
file=api/public-face.txt
# Compare with where this work left the base, so what the base gained since
# does not read as removed here.
base=$(git merge-base "$ref" HEAD)

if ! git cat-file -e "$base:$file" 2>/dev/null; then
	echo "$ref has no $file: nothing to compare."
	exit 0
fi

old=$(mktemp)
removed=$(mktemp)
git show "$base:$file" | grep -v '^#' | grep -v '^$' | sort -u >"$old"
grep -v '^#' "$file" | grep -v '^$' | sort -u | comm -23 "$old" - >"$removed"

if [ ! -s "$removed" ]; then
	echo "No line of $file was removed: nothing breaks."
	exit 0
fi

echo "Removed from $file since $ref:"
sed 's/^/  /' "$removed"

failed=0
if ! printf '%s\n' "$title" | grep -Eq '^[a-z]+(\([^)]*\))?!: '; then
	echo "A removed line is a breaking change. Give the pull request a breaking title, such as \"feat(humagen)!: ...\"."
	failed=1
fi
if git diff --quiet "$base" -- docs/guides/upgrading.md; then
	echo "A removed line is a breaking change. Say in docs/guides/upgrading.md what a program built on humagen does about it."
	failed=1
fi
exit "$failed"
