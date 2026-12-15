#!/usr/bin/env sh
set -eu

OSF_REPO="${OSF_REPO:-ifokeev/open-software-factory}"
OSF_VERSION="${OSF_VERSION:-latest}"
OSF_INSTALL_DIR="${OSF_INSTALL_DIR:-$HOME/.local/bin}"
OSF_BINARIES="${OSF_BINARIES:-osf osf-run}"
OSF_USE_GH="${OSF_USE_GH:-0}"

detect_os() {
  case "$(uname -s)" in
    Darwin) echo "darwin" ;;
    Linux) echo "linux" ;;
    *)
      echo "Unsupported OS: $(uname -s)" >&2
      exit 1
      ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    arm64|aarch64) echo "arm64" ;;
    x86_64|amd64) echo "amd64" ;;
    *)
      echo "Unsupported architecture: $(uname -m)" >&2
      exit 1
      ;;
  esac
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    echo "Neither sha256sum nor shasum found to verify downloads." >&2
    exit 1
  fi
}

download_via_curl() {
  asset="$1"
  dest="$2"
  if [ "$OSF_VERSION" = "latest" ]; then
    url="https://github.com/${OSF_REPO}/releases/latest/download/${asset}"
  else
    url="https://github.com/${OSF_REPO}/releases/download/${OSF_VERSION}/${asset}"
  fi
  curl -fsSL -o "$dest" "$url"
}

download_via_gh() {
  pattern="$1"
  dir="$2"
  if [ "$OSF_VERSION" = "latest" ]; then
    gh release download --repo "$OSF_REPO" --pattern "$pattern" --dir "$dir" --clobber
  else
    gh release download "$OSF_VERSION" --repo "$OSF_REPO" --pattern "$pattern" --dir "$dir" --clobber
  fi
}

fetch_asset() {
  asset="$1"
  dest="$2"
  if [ "$OSF_USE_GH" = "1" ]; then
    download_via_gh "$asset" "$TMPDIR_OSF"
    return $?
  fi
  if ! download_via_curl "$asset" "$dest" 2>/dev/null; then
    if command -v gh >/dev/null 2>&1; then
      download_via_gh "$asset" "$TMPDIR_OSF"
      return $?
    fi
    echo "Failed to download ${asset} from ${OSF_REPO} (${OSF_VERSION})." >&2
    echo "If ${OSF_REPO} is private, authenticate GitHub CLI (\`gh auth login\`) or build from source (\`make install\`)." >&2
    exit 1
  fi
}

OS="$(detect_os)"
ARCH="$(detect_arch)"

TMPDIR_OSF="$(mktemp -d)"
trap 'rm -rf "$TMPDIR_OSF"' EXIT INT TERM

echo "Installing Open Software Factory (${OS}/${ARCH}, version=${OSF_VERSION}) from ${OSF_REPO}..."

fetch_asset "checksums.txt" "$TMPDIR_OSF/checksums.txt"
mkdir -p "$OSF_INSTALL_DIR"

for bin in $OSF_BINARIES; do
  asset="${bin}-${OS}-${ARCH}"
  target="$TMPDIR_OSF/$asset"
  fetch_asset "$asset" "$target"

  expected="$(awk -v name="$asset" '$2 == name {print $1}' "$TMPDIR_OSF/checksums.txt")"
  if [ -z "$expected" ]; then
    echo "Checksum entry for ${asset} not found in checksums.txt" >&2
    exit 1
  fi
  actual="$(sha256_file "$target")"
  if [ "$expected" != "$actual" ]; then
    echo "Checksum mismatch for ${asset}: expected ${expected}, got ${actual}" >&2
    exit 1
  fi

  install -m 0755 "$target" "$OSF_INSTALL_DIR/$bin"
  echo "  installed $OSF_INSTALL_DIR/$bin (sha256 verified)"
done

case ":$PATH:" in
  *":$OSF_INSTALL_DIR:"*) ;;
  *)
    echo ""
    echo "Add $OSF_INSTALL_DIR to your PATH:"
    echo "  export PATH=\"$OSF_INSTALL_DIR:\$PATH\""
    ;;
esac
