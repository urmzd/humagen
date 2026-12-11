#!/bin/sh
# Install the Humagen server, humagenctl: one binary that carries the API,
# the agents and the web console. The humagen command is the separate CLI
# (https://github.com/urmzd/humagen-cli), which this script does not install.
#
#   curl -fsSL https://raw.githubusercontent.com/urmzd/humagen/main/install.sh | sh
#
# Then `humagenctl start` and open http://127.0.0.1:8080.
#
# HUMAGEN_VERSION   a release tag such as v0.250.0 (default: the latest)
# HUMAGEN_INSTALL   the directory for the binary (default: ~/.local/bin)
# HUMAGEN_DOWNLOAD  a mirror holding the release's files (default: GitHub)
#
# Linux and macOS, amd64 and arm64. The download is checked against the
# release's SHA256SUMS.
set -eu

repo=urmzd/humagen
version=${HUMAGEN_VERSION:-latest}
bindir=${HUMAGEN_INSTALL:-$HOME/.local/bin}

say() { printf 'humagen-install: %s\n' "$*" >&2; }
fail() { say "$*"; exit 1; }

case $(uname -s) in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) fail "unsupported system $(uname -s): build from source (https://github.com/$repo#installation)" ;;
esac
case $(uname -m) in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) fail "unsupported architecture $(uname -m)" ;;
esac

if [ "$version" = latest ]; then
	base="https://github.com/$repo/releases/latest/download"
else
	base="https://github.com/$repo/releases/download/$version"
fi
base=${HUMAGEN_DOWNLOAD:-$base}
asset="humagen_${os}_${arch}.tar.gz"

if command -v curl >/dev/null 2>&1; then
	fetch() { curl -fsSL "$1" -o "$2"; }
elif command -v wget >/dev/null 2>&1; then
	fetch() { wget -q "$1" -O "$2"; }
else
	fail "needs curl or wget"
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

say "downloading $asset ($version)"
fetch "$base/$asset" "$tmp/$asset" || fail "cannot download $base/$asset"
fetch "$base/SHA256SUMS" "$tmp/SHA256SUMS" || fail "cannot download $base/SHA256SUMS"

want=$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1 }' "$tmp/SHA256SUMS")
[ -n "$want" ] || fail "$asset is not in SHA256SUMS"
if command -v sha256sum >/dev/null 2>&1; then
	got=$(sha256sum "$tmp/$asset" | awk '{print $1}')
else
	got=$(shasum -a 256 "$tmp/$asset" | awk '{print $1}')
fi
[ "$got" = "$want" ] || fail "checksum mismatch for $asset"

tar -xzf "$tmp/$asset" -C "$tmp"
mkdir -p "$bindir"
binary="$tmp/humagenctl"
# Older release archives used the original executable name.
[ -f "$binary" ] || binary="$tmp/humagen"
install -m 0755 "$binary" "$bindir/humagenctl" 2>/dev/null || {
	cp "$binary" "$bindir/humagenctl"
	chmod 0755 "$bindir/humagenctl"
}
say "installed $("$bindir/humagenctl" version 2>/dev/null || echo humagenctl) to $bindir/humagenctl"
# Earlier releases installed the server as humagen. That name now belongs to
# the CLI, so leave the file alone and warn only when it is the server: a
# server binary holds the package path of its command tree, which the CLI
# never imports (it builds on pkg/client alone).
if [ -f "$bindir/humagen" ] && LC_ALL=C grep -q 'github.com/urmzd/humagen/internal/app' "$bindir/humagen" 2>/dev/null; then
	say "$bindir/humagen is the server from an earlier release. Remove it and run humagenctl instead"
fi

case ":$PATH:" in
	*":$bindir:"*) ;;
	*) say "add $bindir to your PATH, for example: export PATH=\"$bindir:\$PATH\"" ;;
esac
say "next: humagenctl start, then open http://127.0.0.1:8080"
