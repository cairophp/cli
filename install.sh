#!/bin/sh
# Installs the cairo CLI (cairophp/cli) on Linux or macOS:
#
#   curl -fsSL https://raw.githubusercontent.com/cairophp/cli/main/install.sh | sh
#
# It downloads the newest release for this machine, checks it against the
# release's SHA256SUMS and against the release's attestation: built by
# cairophp/cli's release workflow, at the commit of the release's tag. That
# check needs GitHub's CLI (gh), installed, signed in and new enough to have
# "gh attestation verify --source-digest"; without it the script says so and
# goes by SHA256SUMS. Every release after 0.1.1 has an
# attestation, so one that shows none is refused. It puts the CLI in
# $CAIRO_BIN (default: ~/.local/bin).
# CAIRO_CLI_VERSION=v0.1.0 installs that release instead.
# CAIRO_REQUIRE_ATTESTATION=1 installs nothing that was not checked so, and
# =0 also installs a release whose attestation is missing.
set -eu

repo=cairophp/cli
bin="${CAIRO_BIN:-$HOME/.local/bin}"

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) echo "install.sh: $(uname -s) is not Linux or macOS; on Windows download cairo-windows-amd64.exe from https://github.com/$repo/releases" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) echo "install.sh: no build for $(uname -m)" >&2; exit 1 ;;
esac
asset="cairo-$os-$arch"

# The release's tag first, so that every file is that release's.
if [ -n "${CAIRO_CLI_VERSION:-}" ]; then
  version="$CAIRO_CLI_VERSION"
else
  version="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$repo/releases/latest")"
  version="${version##*/}"
fi
case "$version" in
  "" | *[!0-9A-Za-z.-]*) echo "install.sh: $version is no release of $repo" >&2; exit 1 ;;
  v[0-9]*) ;;
  *) echo "install.sh: $version is no release of $repo (a release is named as v0.1.0)" >&2; exit 1 ;;
esac
base="https://github.com/$repo/releases/download/$version"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
curl -fsSL -o "$tmp/$asset" "$base/$asset"
curl -fsSL -o "$tmp/SHA256SUMS" "$base/SHA256SUMS"

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{ print $1 }'
  else
    shasum -a 256 "$1" | awk '{ print $1 }'
  fi
}
want="$(awk -v a="$asset" '$2 == a { print $1 }' "$tmp/SHA256SUMS")"
got="$(sha256 "$tmp/$asset")"
if [ -z "$want" ] || [ "$got" != "$want" ]; then
  echo "install.sh: $asset does not match the release's SHA256SUMS: not installed" >&2
  exit 1
fi

# Who built it. The releases up to 0.1.1 are from before attestations and
# have none: each is taken only with the SHA256SUMS it was published with,
# whose SHA-256 is here. Every later one has its own attestation: where it
# is missing it was taken away, which is refused as an attestation that
# does not vouch is. A check that cannot be made here (no gh) is said.
require="${CAIRO_REQUIRE_ATTESTATION:-}"
case "$version" in
  v0.1.0) pinned=4e00883de38cb6466cc4971d45bbbbaaaf9e0e4eb5472dc86db7644103f640bd ;;
  v0.1.1) pinned=72c7140c18721484f01e677f47c5220d3aa48ded8d7b047a23438d363f3c4028 ;;
  *) pinned="" ;;
esac
attested=1
if [ -n "$pinned" ]; then
  if [ "$(sha256 "$tmp/SHA256SUMS")" != "$pinned" ]; then
    echo "install.sh: SHA256SUMS of $version is not the one it was released with: not installed" >&2
    exit 1
  fi
  attested=""
fi
unchecked() {
  if [ "$require" = 1 ]; then
    echo "install.sh: $asset $1, and CAIRO_REQUIRE_ATTESTATION=1 refuses it: not installed" >&2
    exit 1
  fi
  echo "install.sh: warning: $asset $1: checked by SHA256SUMS alone" >&2
}
# A gh from before "gh attestation", or before its --source-digest, cannot
# make the check: that is a check not made, not an attestation that fails.
can_verify() {
  case "$(gh attestation verify --help 2>/dev/null)" in
    *--source-digest*) return 0 ;;
  esac
  return 1
}
code="$(curl -sSL -o "$tmp/attestation.sigstore.json" -w '%{http_code}' "$base/attestation.sigstore.json" 2>/dev/null)" || code=000
if [ "$code" = 404 ] && [ -n "$attested" ] && [ "$require" != 0 ]; then
  echo "install.sh: $asset of $version has no attestation, and every release after 0.1.1 has one: not installed (CAIRO_REQUIRE_ATTESTATION=0 installs it by SHA256SUMS alone)" >&2
  exit 1
elif [ "$code" = 404 ] && [ -z "$attested" ]; then
  unchecked "is from before attestations"
elif [ "$code" = 404 ]; then
  unchecked "has no attestation"
elif [ "$code" != 200 ]; then
  unchecked "could not be checked (its attestation could not be downloaded)"
elif ! command -v gh >/dev/null 2>&1; then
  unchecked "could not be checked (install GitHub's CLI, gh, to check it)"
elif ! gh auth status >/dev/null 2>&1; then
  unchecked "could not be checked (gh is not signed in: gh auth login)"
elif ! can_verify; then
  unchecked "could not be checked (this gh is too old to check an attestation: update it)"
elif ! commit="$(gh api "repos/$repo/commits/tags/$version" --jq .sha 2>/dev/null)" || [ "${#commit}" != 40 ]; then
  unchecked "could not be checked (the commit of $version could not be read)"
elif ! gh attestation verify "$tmp/$asset" --bundle "$tmp/attestation.sigstore.json" \
    --repo "$repo" --signer-workflow "$repo/.github/workflows/release.yml" --source-digest "$commit" >"$tmp/verify.log" 2>&1; then
  # The workflow vouched for every release it made: --source-digest is what
  # makes this attestation the one of this release.
  cat "$tmp/verify.log" >&2
  echo "install.sh: $asset is not vouched for by the attestation of $version: not installed" >&2
  exit 1
fi

mkdir -p "$bin"
chmod 755 "$tmp/$asset"
mv "$tmp/$asset" "$bin/cairo"
echo "Installed $("$bin/cairo" version | head -n 1) in $bin/cairo"
case ":$PATH:" in
  *":$bin:"*)
    first="$(command -v cairo || true)"
    if [ -n "$first" ] && [ "$first" != "$bin/cairo" ]; then
      echo "Another cairo comes first on your PATH: $first (the runtime that cairophp/cairo's install.sh puts there?)."
      echo "The CLI installs and runs the runtime itself: remove that one, or put $bin before its directory."
    fi ;;
  *) echo "Add $bin to your PATH to run cairo from anywhere." ;;
esac
