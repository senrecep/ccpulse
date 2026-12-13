#!/bin/sh
# Install the ccpulse binary from a GitHub release.
#
#   curl -fsSL https://raw.githubusercontent.com/senrecep/ccpulse/main/install.sh | sh
#   curl -fsSL .../install.sh | sh -s -- --wire     # also point Claude Code at it
#
# Environment:
#   CCPULSE_VERSION      tag to install, e.g. v0.1.0 (default: latest release)
#   CCPULSE_INSTALL_DIR  target directory (default: $HOME/.local/bin)
#   CCPULSE_WIRE=1       run "ccpulse install" afterwards, same as --wire
#   CCPULSE_BASE_URL     download base, for mirrors and testing
#                        (default: https://github.com/senrecep/ccpulse/releases/download)
set -eu

repo="senrecep/ccpulse"
wire="${CCPULSE_WIRE:-0}"
for arg in "$@"; do
	case "$arg" in
	--wire) wire=1 ;;
	-h | --help)
		sed -n '2,12p' "$0" 2>/dev/null || true
		exit 0
		;;
	*)
		echo "ccpulse install: unknown argument $arg" >&2
		exit 2
		;;
	esac
done

fail() {
	echo "ccpulse install: $*" >&2
	echo "You can also build from source: go install github.com/$repo@latest" >&2
	exit 1
}

need() { command -v "$1" >/dev/null 2>&1 || fail "$1 is required"; }
need uname
need tar
need curl

case "$(uname -s)" in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) fail "unsupported OS $(uname -s)" ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) fail "unsupported CPU $(uname -m)" ;;
esac
# A shell under Rosetta reports x86_64 on Apple Silicon; the native binary starts faster.
if [ "$os" = darwin ] && [ "$arch" = amd64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null)" = 1 ]; then
	arch=arm64
fi

tag="${CCPULSE_VERSION:-}"
if [ -z "$tag" ]; then
	tag=$(curl -fsSL "https://api.github.com/repos/$repo/releases/latest" |
		sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1) ||
		fail "could not look up the latest release"
	[ -n "$tag" ] || fail "could not look up the latest release"
fi
version="${tag#v}"
base="${CCPULSE_BASE_URL:-https://github.com/$repo/releases/download}/$tag"
archive="ccpulse_${version}_${os}_${arch}.tar.gz"

if command -v sha256sum >/dev/null 2>&1; then
	sha() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then
	sha() { shasum -a 256 "$1" | cut -d' ' -f1; }
else
	fail "sha256sum or shasum is required to verify the download"
fi

tmp=$(mktemp -d 2>/dev/null || mktemp -d -t ccpulse)
trap 'rm -rf "$tmp"' EXIT INT TERM

echo "Downloading ccpulse $tag ($os/$arch)"
curl -fsSL -o "$tmp/$archive" "$base/$archive" || fail "download failed: $base/$archive"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt" || fail "download failed: $base/checksums.txt"

want=$(awk -v f="$archive" '$2 == f || $2 == "*" f { print $1 }' "$tmp/checksums.txt")
[ -n "$want" ] || fail "$archive is not listed in checksums.txt"
got=$(sha "$tmp/$archive")
[ "$want" = "$got" ] || fail "checksum mismatch for $archive (want $want, got $got)"

tar -xzf "$tmp/$archive" -C "$tmp" ccpulse 2>/dev/null || tar -xzf "$tmp/$archive" -C "$tmp" ./ccpulse ||
	fail "archive does not contain ccpulse"

dir="${CCPULSE_INSTALL_DIR:-$HOME/.local/bin}"
mkdir -p "$dir"
# Write next to the target and rename, so a running status line never sees a half-written binary.
cp "$tmp/ccpulse" "$dir/.ccpulse.new"
chmod 755 "$dir/.ccpulse.new"
mv -f "$dir/.ccpulse.new" "$dir/ccpulse"
echo "Installed $dir/ccpulse"

case ":$PATH:" in
*":$dir:"*) ;;
*) echo "Note: $dir is not in your PATH. Add it to your shell profile to run ccpulse by name." ;;
esac

if [ "$wire" = 1 ]; then
	"$dir/ccpulse" install
else
	echo "Next: run '$dir/ccpulse install' to set it as the Claude Code status line."
fi
