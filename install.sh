#!/bin/sh
# Installer for claude-readout. Works two ways:
#   - from a clone:  ./install.sh
#   - via curl:      curl -fsSL https://raw.githubusercontent.com/SteveVitali/claude-readout/main/install.sh | sh
#
# Downloads the prebuilt binary for this OS and architecture from the GitHub
# release, verifies its checksum, and installs it. No Go toolchain, no runtime
# dependency, and no network access once it is installed — ever. Run
# `./install.sh --help` for the options.

set -eu

REPO="${CLAUDE_READOUT_REPO:-SteveVitali/claude-readout}"
PREFIX="${CLAUDE_READOUT_PREFIX:-$HOME/.local/bin}"
VERSION="${CLAUDE_READOUT_VERSION:-}"
# Both URLs are overridable so that scripts/release-check.sh can point the
# installer at a locally-served copy of a build and exercise the whole download
# path offline.
DOWNLOAD_BASE="${CLAUDE_READOUT_DOWNLOAD_BASE:-https://github.com/$REPO/releases/download}"
LATEST_URL="${CLAUDE_READOUT_LATEST_URL:-https://api.github.com/repos/$REPO/releases/latest}"
DRY_RUN=0

die() {
  echo "claude-readout install: $*" >&2
  exit 1
}

need() {
  command -v "$1" >/dev/null 2>&1 || die "$1 is required but was not found on PATH."
}

# Written out rather than read back from "$0": under `curl ... | sh` there is no
# script file to read.
usage() {
  cat <<'EOF'
claude-readout installer

Usage:
  ./install.sh [--version <tag>] [--prefix <dir>] [--dry-run]
  curl -fsSL <raw-url>/install.sh | sh
  curl -fsSL <raw-url>/install.sh | sh -s -- --dry-run

Options:
  --version <tag>   install a specific release (default: the latest)
  --prefix <dir>    install into <dir> (default: ~/.local/bin)
  --dry-run         print the plan and exit without downloading or writing
  -h, --help        this message

Environment (each flag has one):
  CLAUDE_READOUT_VERSION, CLAUDE_READOUT_PREFIX, CLAUDE_READOUT_REPO
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --version) [ $# -ge 2 ] || die "--version needs a value."; VERSION="$2"; shift 2 ;;
    --version=*) VERSION="${1#--version=}"; shift ;;
    --prefix) [ $# -ge 2 ] || die "--prefix needs a value."; PREFIX="$2"; shift 2 ;;
    --prefix=*) PREFIX="${1#--prefix=}"; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "unknown argument: $1 (try --help)" ;;
  esac
done

# --- platform ----------------------------------------------------------------
# These four are the non-Windows half of .goreleaser.yaml's six targets, and
# internal/distcheck asserts the two lists still agree. Windows is deliberately
# not installed from here — see the message below.

uname_s="$(uname -s)"
uname_m="$(uname -m)"

case "$uname_s" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  MINGW* | MSYS* | CYGWIN* | Windows_NT)
    cat >&2 <<'EOF'
claude-readout install: this shell installer does not install the Windows build.

On Windows, use one of:
  scoop install claude-readout
  winget install SteveVitali.claude-readout
  # or download claude-readout_<version>_windows_<arch>.zip from the releases page
EOF
    exit 1
    ;;
  *) die "unsupported operating system: $uname_s (supported: macOS, Linux)." ;;
esac

case "$uname_m" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) die "unsupported architecture: $uname_m (supported: x86_64/amd64, arm64/aarch64)." ;;
esac

# --- what we would install ---------------------------------------------------

if [ -n "$VERSION" ]; then
  # The tag carries a leading v; the artefact names do not.
  tag="$VERSION"
  case "$tag" in v*) ;; *) tag="v$tag" ;; esac
  bare="${tag#v}"
else
  if [ "$DRY_RUN" -eq 1 ]; then
    tag='<latest>'
    bare='<latest>'
  else
    need curl
    tag="$(curl -fsSL "$LATEST_URL" |
      sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1)"
    [ -n "$tag" ] || die "could not resolve the latest release from $LATEST_URL."
    bare="${tag#v}"
  fi
fi

archive="claude-readout_${bare}_${os}_${arch}.tar.gz"
url="$DOWNLOAD_BASE/$tag/$archive"
target="$PREFIX/claude-readout"

if [ "$DRY_RUN" -eq 1 ]; then
  echo "claude-readout install plan"
  echo "  platform: $os/$arch"
  echo "  version:  $tag"
  echo "  archive:  $archive"
  echo "  url:      $url"
  echo "  install:  $target"
  echo "dry run: nothing was downloaded, and nothing was written."
  exit 0
fi

# --- install -----------------------------------------------------------------

need curl
need tar

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT INT TERM

echo "Downloading $archive ($tag)..."
curl -fsSL "$url" -o "$tmp/$archive" ||
  die "download failed: $url"

# Checksum verification is not optional: this writes an executable onto PATH.
if command -v sha256sum >/dev/null 2>&1; then
  sha_cmd="sha256sum"
elif command -v shasum >/dev/null 2>&1; then
  sha_cmd="shasum -a 256"
else
  die "neither sha256sum nor shasum was found; cannot verify the download."
fi

curl -fsSL "$DOWNLOAD_BASE/$tag/checksums.txt" -o "$tmp/checksums.txt" ||
  die "could not download checksums.txt for $tag."
expected="$(sed -n "s/^\([0-9a-f]\{64\}\)  *$archive\$/\1/p" "$tmp/checksums.txt")"
[ -n "$expected" ] || die "$archive is not listed in checksums.txt for $tag."
# shellcheck disable=SC2086 # sha_cmd is a command plus its flags, deliberately split.
actual="$($sha_cmd "$tmp/$archive" | cut -d' ' -f1)"
[ "$expected" = "$actual" ] ||
  die "checksum mismatch for $archive: expected $expected, got $actual."

tar -xzf "$tmp/$archive" -C "$tmp" claude-readout ||
  die "could not extract claude-readout from $archive."

mkdir -p "$PREFIX"
# Install to a temporary name and rename, so an in-use binary is replaced
# atomically rather than truncated under a running Claude Code.
cp "$tmp/claude-readout" "$target.new"
chmod 0755 "$target.new"
mv "$target.new" "$target"

echo "Installed: $target ($("$target" version 2>/dev/null || echo "$tag"))"

case ":$PATH:" in
  *":$PREFIX:"*) ;;
  *)
    echo ""
    echo "NOTE: $PREFIX is not on your PATH. Add this to your shell profile:"
    echo "  export PATH=\"$PREFIX:\$PATH\""
    ;;
esac

cat <<'EOF'

Next steps:
  claude-readout init      # detect this terminal and patch ~/.claude/settings.json
  claude-readout preview   # see it without restarting Claude Code
  claude-readout doctor    # diagnose fonts, colours and the install
EOF
