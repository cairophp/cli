#!/bin/sh
# Installs the cairo CLI (cairophp/cli) on Linux or macOS:
#
#   curl -fsSL https://raw.githubusercontent.com/cairophp/cli/main/install.sh | sh
#
# It downloads the newest release for this machine, checks it against the
# release's SHA256SUMS and, where GitHub's CLI (gh) is installed and signed
# in, against the release's attestation: built by cairophp/cli's release
# workflow. It puts it in $CAIRO_BIN (default: ~/.local/bin).
# CAIRO_CLI_VERSION=v0.1.0 installs that release instead.
# CAIRO_REQUIRE_ATTESTATION=1 installs nothing that was not checked so.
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

if [ -n "${CAIRO_CLI_VERSION:-}" ]; then
  base="https://github.com/$repo/releases/download/$CAIRO_CLI_VERSION"
else
  base="https://github.com/$repo/releases/latest/download"
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
curl -fsSL -o "$tmp/$asset" "$base/$asset"
curl -fsSL -o "$tmp/SHA256SUMS" "$base/SHA256SUMS"

want="$(awk -v a="$asset" '$2 == a { print $1 }' "$tmp/SHA256SUMS")"
if command -v sha256sum >/dev/null 2>&1; then
  got="$(sha256sum "$tmp/$asset" | awk '{ print $1 }')"
else
  got="$(shasum -a 256 "$tmp/$asset" | awk '{ print $1 }')"
fi
if [ -z "$want" ] || [ "$got" != "$want" ]; then
  echo "install.sh: $asset does not match the release's SHA256SUMS: not installed" >&2
  exit 1
fi

# Who built it: a release from before attestations has none, and a check
# that cannot be made is said, unless CAIRO_REQUIRE_ATTESTATION=1.
unchecked() {
  if [ "${CAIRO_REQUIRE_ATTESTATION:-}" = 1 ]; then
    echo "install.sh: $asset $1, and CAIRO_REQUIRE_ATTESTATION=1 refuses it: not installed" >&2
    exit 1
  fi
  echo "install.sh: warning: $asset $1: checked by SHA256SUMS alone" >&2
}
if ! curl -fsSL -o "$tmp/attestation.sigstore.json" "$base/attestation.sigstore.json" 2>/dev/null; then
  unchecked "has no attestation"
elif ! command -v gh >/dev/null 2>&1; then
  unchecked "could not be checked (install GitHub's CLI, gh, to check it)"
elif ! gh auth status >/dev/null 2>&1; then
  unchecked "could not be checked (gh is not signed in: gh auth login)"
elif ! gh attestation verify "$tmp/$asset" --bundle "$tmp/attestation.sigstore.json" \
    --repo "$repo" --signer-workflow "$repo/.github/workflows/release.yml" >"$tmp/verify.log" 2>&1; then
  cat "$tmp/verify.log" >&2
  echo "install.sh: $asset is not vouched for by the release's attestation: not installed" >&2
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
