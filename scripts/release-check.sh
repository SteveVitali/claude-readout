#!/bin/sh
# Rehearses the release without releasing anything (SPEC §12.2).
#
# Runs `goreleaser release --snapshot --clean` and then asserts what the real
# release depends on: that the six §7.1 targets are built and archived, that the
# checksums cover them, that the binaries actually run and carry their version,
# that the Homebrew formula and the Scoop/winget manifests render, and — the one
# that catches the classic silent breakage — that `install.sh` can install the
# artefacts this build just produced, served from a local directory.
#
#   scripts/release-check.sh [--skip-build]
#
# Publishes nothing, tags nothing, and touches no repository but this one.
set -eu

root="$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$root"

dist="$root/dist"
skip_build=0
failures=0

case "${1:-}" in
  --skip-build) skip_build=1 ;;
  '') ;;
  *) echo "usage: scripts/release-check.sh [--skip-build]" >&2; exit 2 ;;
esac

ok() { printf '  ok    %s\n' "$*"; }
# A check that did not run is reported as skipped, never as passed.
skip() { printf '  skip  %s\n' "$*"; }
bad() { printf '  FAIL  %s\n' "$*" >&2; failures=$((failures + 1)); }
section() { printf '\n%s\n' "$*"; }

contains() { # file, literal string, label
  if grep -qF -- "$2" "$1"; then ok "$3"; else bad "$3 — not found in $1: $2"; fi
}

# --- 1. build ----------------------------------------------------------------

section "snapshot build"
if [ "$skip_build" -eq 1 ]; then
  skip "build (--skip-build); reusing $dist"
else
  command -v goreleaser >/dev/null 2>&1 ||
    { echo "goreleaser is required: https://goreleaser.com/install/" >&2; exit 2; }
  # --snapshot is load-bearing: it is what makes this rehearsal incapable of
  # publishing a release, a tag, or a tap commit.
  log="$(mktemp)"
  goreleaser release --snapshot --clean >"$log" 2>&1 || {
    tail -30 "$log" >&2
    echo "goreleaser failed; full log: $log" >&2
    exit 1
  }
  rm -f "$log"
  ok "goreleaser release --snapshot --clean"
fi

[ -d "$dist" ] || { echo "no $dist directory; run without --skip-build" >&2; exit 1; }

version="$(sed -n 's/.*"version":"\([^"]*\)".*/\1/p' "$dist/metadata.json" | head -n 1)"
[ -n "$version" ] || { echo "could not read the version from $dist/metadata.json" >&2; exit 1; }
ok "version $version"

# --- 2. the six artefacts ----------------------------------------------------

section "artefacts (SPEC §7.1: six targets)"
targets="darwin_amd64.tar.gz darwin_arm64.tar.gz linux_amd64.tar.gz linux_arm64.tar.gz windows_amd64.zip windows_arm64.zip"
for t in $targets; do
  f="$dist/claude-readout_${version}_${t}"
  if [ -f "$f" ]; then ok "$(basename "$f")"; else bad "missing artefact: $(basename "$f")"; fi
done

found="$(find "$dist" -maxdepth 1 -type f \( -name '*.tar.gz' -o -name '*.zip' \) | wc -l | tr -d ' ')"
if [ "$found" = "6" ]; then ok "exactly 6 archives"; else bad "expected 6 archives, found $found"; fi

# --- 3. checksums ------------------------------------------------------------

section "checksums"
if [ -f "$dist/checksums.txt" ]; then
  for t in $targets; do
    name="claude-readout_${version}_${t}"
    if grep -q "  $name\$" "$dist/checksums.txt"; then ok "checksummed: $name"
    else bad "not listed in checksums.txt: $name"; fi
  done
else
  bad "missing $dist/checksums.txt"
fi

# --- 4. the binaries run and know their version ------------------------------

section "built binary"
case "$(uname -s)" in
  Darwin) host_os=darwin ;;
  Linux) host_os=linux ;;
  *) host_os='' ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) host_arch=amd64 ;;
  arm64 | aarch64) host_arch=arm64 ;;
  *) host_arch='' ;;
esac

host_bin=''
if [ -n "$host_os" ] && [ -n "$host_arch" ]; then
  host_bin="$(find "$dist" -maxdepth 2 -type f -name claude-readout \
    -path "*_${host_os}_${host_arch}*" | head -n 1)"
fi
if [ -n "$host_bin" ]; then
  out="$("$host_bin" version)"
  case "$out" in
    *"$version"*) ok "binary reports its version: $out" ;;
    # An empty -X target silently leaves "dev" behind, which is exactly the
    # kind of thing nobody notices until the release is out.
    *) bad "binary version does not carry the ldflags version ($version): $out" ;;
  esac
else
  skip "no host-native binary to run on $(uname -s)/$(uname -m)"
fi

# --- 5. Homebrew formula -----------------------------------------------------

section "homebrew formula"
rendered="$dist/homebrew/Formula/claude-readout.rb"
if [ -f "$rendered" ]; then
  ok "rendered $rendered"
  contains "$rendered" 'class ClaudeReadout < Formula' "class name"
  contains "$rendered" 'desc "Terminal-aware status line for Claude Code"' "description"
  contains "$rendered" 'homepage "https://github.com/SteveVitali/claude-readout"' "homepage"
  contains "$rendered" 'license "MIT"' "license"
  contains "$rendered" 'bin.install "claude-readout"' "install stanza"
  contains "$rendered" 'system "#{bin}/claude-readout", "version"' "test stanza (SPEC §12.2)"

  urls="$(grep -c '^ *url "' "$rendered" || true)"
  shas="$(grep -c '^ *sha256 "' "$rendered" || true)"
  if [ "$urls" = "4" ] && [ "$shas" = "4" ]; then
    ok "4 url/sha256 pairs (macOS + Linux, both arches)"
  else
    bad "expected 4 url and 4 sha256 lines, got $urls/$shas"
  fi
  # Windows is Scoop's and winget's job; a windows url here would be a broken
  # formula, not a bonus.
  if grep -q 'windows' "$rendered"; then bad "formula references a windows artefact"; else ok "no windows artefact in the formula"; fi

  for f in "$rendered" "$root/Formula/claude-readout.rb"; do
    if command -v ruby >/dev/null 2>&1; then
      label="in-repo"
      [ "$f" = "$rendered" ] && label="rendered"
      if ruby -c "$f" >/dev/null 2>&1; then ok "ruby syntax ($label formula)"
      else bad "ruby syntax error in $f"; fi
    fi
  done
else
  bad "goreleaser did not render a formula at $rendered"
fi

# --- 6. Windows package manifests --------------------------------------------

section "scoop + winget manifests"
scoop="$dist/scoop/claude-readout.json"
if [ -f "$scoop" ]; then
  contains "$scoop" "\"version\": \"$version\"" "scoop manifest version"
  contains "$scoop" '"claude-readout.exe"' "scoop manifest binary"
else
  bad "missing $scoop"
fi

winget_dir="$dist/winget/manifests/s/SteveVitali/claude-readout/$version"
for m in SteveVitali.claude-readout.yaml SteveVitali.claude-readout.installer.yaml SteveVitali.claude-readout.locale.en-US.yaml; do
  if [ -f "$winget_dir/$m" ]; then ok "winget manifest: $m"; else bad "missing winget manifest: $winget_dir/$m"; fi
done

# --- 7. install.sh installs what this build produced -------------------------

section "install.sh against the built artefacts"
if [ -z "$host_os" ] || [ -z "$host_arch" ]; then
  skip "install.sh does not target $(uname -s)"
elif ! command -v python3 >/dev/null 2>&1; then
  skip "no python3 for the local file server"
else
  tag="v$version"
  serve="$(mktemp -d)"
  mkdir -p "$serve/$tag"
  cp "$dist"/claude-readout_"$version"_*.tar.gz "$dist"/claude-readout_"$version"_*.zip \
    "$dist/checksums.txt" "$serve/$tag/"
  prefix="$serve/bin"

  # A real HTTP download, from a real archive, verified against the real
  # checksums file — everything except the internet.
  # exec, so that $! is the server itself and killing it below actually kills
  # it. -u, because without it the "Serving HTTP on ... port N" line sits in a
  # buffer and the port never arrives.
  (cd "$serve" && exec python3 -u -m http.server 0 --bind 127.0.0.1) \
    >"$serve/server.log" 2>&1 &
  server_pid=$!
  port=''
  i=0
  while [ "$i" -lt 50 ]; do
    port="$(sed -n 's/.*port \([0-9]*\).*/\1/p' "$serve/server.log" | head -n 1)"
    [ -n "$port" ] && break
    i=$((i + 1))
    sleep 0.1
  done
  if [ -z "$port" ]; then
    bad "could not start a local file server"
  else
    if CLAUDE_READOUT_DOWNLOAD_BASE="http://127.0.0.1:$port" \
       "$root/install.sh" --version "$version" --prefix "$prefix" >"$serve/install.log" 2>&1; then
      if [ -x "$prefix/claude-readout" ] && "$prefix/claude-readout" version | grep -q "$version"; then
        ok "install.sh downloaded, verified, installed and ran $version"
      else
        bad "install.sh reported success but the installed binary did not run"
      fi
    else
      cat "$serve/install.log" >&2
      bad "install.sh failed against the built artefacts"
    fi
  fi
  kill "$server_pid" 2>/dev/null || true
  wait "$server_pid" 2>/dev/null || true
  rm -rf "$serve"
fi

section "result"
if [ "$failures" -eq 0 ]; then
  echo "release rehearsal green — nothing was published."
  exit 0
fi
echo "$failures check(s) failed." >&2
exit 1
