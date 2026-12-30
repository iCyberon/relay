#!/bin/sh
set -eu

REPO="${RELAY_REPO:-icyberon/relay}"
INSTALL_DIR="${RELAY_INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${RELAY_VERSION:-latest}"
SKIP_SKILLS="${RELAY_SKIP_SKILLS:-0}"
SKIP_DESKTOP="${RELAY_SKIP_DESKTOP:-0}"

detect_os() {
  case "$(uname -s)" in
    Darwin) echo "darwin" ;;
    Linux) echo "linux" ;;
    *) echo "unsupported OS: $(uname -s)" >&2; exit 1 ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    arm64|aarch64) echo "arm64" ;;
    x86_64|amd64) echo "amd64" ;;
    *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
  esac
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    echo "error: need sha256sum or shasum to verify download" >&2
    exit 1
  fi
}

OS="$(detect_os)"
ARCH="$(detect_arch)"

if [ "$VERSION" = "latest" ]; then
  TAG="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n1)"
else
  TAG="$VERSION"
fi

if [ -z "$TAG" ]; then
  echo "error: could not determine latest release tag for ${REPO}" >&2
  exit 1
fi

VER="${TAG#v}"
ARCHIVE="relay_${VER}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${TAG}"
TMPDIR="$(mktemp -d)"
trap 'rm -rf "$TMPDIR"' EXIT

echo "Downloading ${ARCHIVE} (${TAG}) from ${REPO}..."
curl -fsSL "${BASE_URL}/${ARCHIVE}" -o "${TMPDIR}/${ARCHIVE}"
curl -fsSL "${BASE_URL}/checksums.txt" -o "${TMPDIR}/checksums.txt"

EXPECTED="$(awk -v file="$ARCHIVE" '$2 ~ file"$" {print $1}' "${TMPDIR}/checksums.txt" | head -n1)"
if [ -z "$EXPECTED" ]; then
  echo "error: checksum entry for ${ARCHIVE} not found" >&2
  exit 1
fi
ACTUAL="$(sha256_file "${TMPDIR}/${ARCHIVE}")"
if [ "$EXPECTED" != "$ACTUAL" ]; then
  echo "error: checksum mismatch (expected ${EXPECTED}, got ${ACTUAL})" >&2
  exit 1
fi

tar -C "$TMPDIR" -xzf "${TMPDIR}/${ARCHIVE}"
mkdir -p "$INSTALL_DIR"
install -m 0755 "${TMPDIR}/relay" "${INSTALL_DIR}/relay"
echo "Installed relay ${TAG} to ${INSTALL_DIR}/relay"

if [ "$SKIP_SKILLS" != "1" ]; then
  echo "Installing SKILL.md for detected harnesses..."
  "${INSTALL_DIR}/relay" skills install --target detected
fi

if [ "$SKIP_DESKTOP" != "1" ]; then
  echo "Setting up desktop app launcher..."
  "${INSTALL_DIR}/relay" desktop install || echo "Note: skipped desktop launcher setup (run 'relay desktop install' later)."
fi

case ":${PATH}:" in
  *":${INSTALL_DIR}:"*) ;;
  *) echo "Note: add ${INSTALL_DIR} to your PATH to run 'relay' directly." ;;
esac
