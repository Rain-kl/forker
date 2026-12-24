#!/bin/sh
set -eu

# One-line installer for Forker CLI.
# Downloads the latest commit-hash release build, verifies SHA-256, and
# atomically installs into INSTALL_DIR (defaults to ~/.local/bin).
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/<owner>/forker/main/install.sh | FORKER_REPO=<owner>/forker sh
#   FORKER_REPO=<owner>/forker INSTALL_DIR=/usr/local/bin sh install.sh
#   sh install.sh --repo <owner>/forker --dir "$HOME/.local/bin"

FORKER_REPO="${FORKER_REPO:-}"
INSTALL_DIR="${INSTALL_DIR:-${HOME}/.local/bin}"
RELEASE_TAG="${FORKER_RELEASE_TAG:-latest}"
BASE_URL="${FORKER_BASE_URL:-}"

usage() {
  cat <<EOF
Usage: install.sh [--repo <owner/repo>] [--dir <install_dir>]

Environment variables:
  FORKER_REPO         GitHub repository in owner/repo format (required unless FORKER_BASE_URL is set)
  INSTALL_DIR         Target directory for the binary (default: \$HOME/.local/bin)
  FORKER_RELEASE_TAG  Release channel ref (default: latest)
  FORKER_BASE_URL     Override download base URL (advanced/mirror/testing)
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --repo)
      [ $# -ge 2 ] || { echo "Error: --repo requires a value" >&2; exit 1; }
      FORKER_REPO="$2"
      shift 2
      ;;
    --dir)
      [ $# -ge 2 ] || { echo "Error: --dir requires a value" >&2; exit 1; }
      INSTALL_DIR="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Error: unknown option: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

if [ -z "$BASE_URL" ]; then
  if [ -z "$FORKER_REPO" ]; then
    echo "Error: FORKER_REPO is required (e.g. FORKER_REPO=owner/forker sh install.sh)." >&2
    exit 1
  fi
  BASE_URL="https://github.com/${FORKER_REPO}/releases/download/${RELEASE_TAG}"
fi

detect_os() {
  case "$(uname -s)" in
    Linux|linux) echo "linux" ;;
    Darwin|darwin) echo "darwin" ;;
    *)
      echo "Error: unsupported OS: $(uname -s)" >&2
      exit 1
      ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *)
      echo "Error: unsupported architecture: $(uname -m)" >&2
      exit 1
      ;;
  esac
}

download() {
  src="$1"
  dst="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$src" -o "$dst"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$dst" "$src"
  else
    echo "Error: curl or wget is required." >&2
    exit 1
  fi
}

verify_checksum() {
  file_name="$1"
  dir="$2"
  expected="$(awk -v f="$file_name" '$2 == f || $2 == "*"f { print $1; exit }' "${dir}/checksums.txt")"
  if [ -z "$expected" ]; then
    echo "Error: checksum entry not found for ${file_name}" >&2
    exit 1
  fi
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "${dir}/${file_name}" | awk '{ print $1 }')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "${dir}/${file_name}" | awk '{ print $1 }')"
  else
    echo "Error: sha256sum or shasum is required to verify download integrity." >&2
    exit 1
  fi
  if [ "$expected" != "$actual" ]; then
    echo "Error: checksum mismatch for ${file_name} (expected ${expected}, got ${actual})" >&2
    exit 1
  fi
}

os="$(detect_os)"
arch="$(detect_arch)"
archive="forker_${os}_${arch}.tar.gz"

tmp_dir="$(mktemp -d)"
trap 'rm -rf "$tmp_dir"' EXIT INT TERM

echo "Downloading ${archive} from ${BASE_URL}..."
download "${BASE_URL}/${archive}" "${tmp_dir}/${archive}"
download "${BASE_URL}/checksums.txt" "${tmp_dir}/checksums.txt"

verify_checksum "$archive" "$tmp_dir"
tar -xzf "${tmp_dir}/${archive}" -C "$tmp_dir"

if [ ! -f "${tmp_dir}/forker" ]; then
  echo "Error: archive did not contain 'forker' binary." >&2
  exit 1
fi

mkdir -p "$INSTALL_DIR"
tmp_bin="${INSTALL_DIR}/.forker.tmp.$$"
cp "${tmp_dir}/forker" "$tmp_bin"
chmod 755 "$tmp_bin"
mv -f "$tmp_bin" "${INSTALL_DIR}/forker"

echo "Installed ${INSTALL_DIR}/forker"
"${INSTALL_DIR}/forker" version

case ":${PATH}:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    echo "Note: ${INSTALL_DIR} is not in your PATH. Add:"
    echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
    ;;
esac
