#!/bin/sh
# Install the jinn helper from this repository's latest GitHub Release:
#   curl -fsSL https://github.com/jinnhaven/skills/releases/latest/download/install.sh | sh
# Downloads the archive for this OS and architecture, verifies its SHA-256
# against the release's checksums.txt (and its build provenance when gh is
# signed in), then installs to ~/.jinn/bin. Any failure stops before install.
# The same steps are written out in references/usage.md#install-jinn.

# Everything runs inside main, so a truncated download executes nothing.
# Each step checks its own status: set -e does not apply inside `main || ...`.
main() {
  set -u
  case "$(uname -s)" in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) echo 'jinn supports Linux and macOS.' >&2; return 1 ;;
  esac
  case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    arm64|aarch64) arch=arm64 ;;
    *) echo 'jinn supports amd64 and arm64.' >&2; return 1 ;;
  esac
  asset="jinn_${os}_${arch}.tar.gz"
  download_dir=$(mktemp -d) || return 1
  trap 'rm -rf "$download_dir"' EXIT HUP INT TERM
  cd "$download_dir" || return 1
  release=https://github.com/jinnhaven/skills/releases/latest/download
  curl --silent --show-error --fail --location --proto '=https' --proto-redir '=https' \
    "$release/$asset" --output "$asset" || return 1
  curl --silent --show-error --fail --location --proto '=https' --proto-redir '=https' \
    "$release/checksums.txt" --output checksums.txt || return 1
  awk -v asset="$asset" '$2 == asset { print; count++ } END { if (count != 1) exit 1 }' \
    checksums.txt > selected-checksum.txt || return 1
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum --check selected-checksum.txt || return 1
  else
    shasum -a 256 --check selected-checksum.txt || return 1
  fi
  # Build-provenance verification, when gh is installed and authenticated:
  if command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then
    gh attestation verify "$asset" --repo jinnhaven/skills || return 1
  fi
  tar -xzf "$asset" jinn || return 1
  install -d -m 700 "$HOME/.jinn" "$HOME/.jinn/bin" || return 1
  install -m 755 jinn "$HOME/.jinn/bin/jinn" || return 1
  echo "Installed jinn to $HOME/.jinn/bin/jinn. Add $HOME/.jinn/bin to PATH."
}

main "$@" || { echo 'jinn installation failed; do not continue.' >&2; exit 1; }
