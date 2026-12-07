#!/usr/bin/env sh
set -eu

REPO="${AGENTSLOT_REPO:-agentslot-ai/cli}"
if [ -n "${AGENTSLOT_DOWNLOAD_BASE:-}" ]; then
  BASE_URL="$(printf '%s' "$AGENTSLOT_DOWNLOAD_BASE" | sed 's:/*$::')"
elif [ -n "${AGENTSLOT_VERSION:-}" ]; then
  BASE_URL="https://github.com/${REPO}/releases/download/${AGENTSLOT_VERSION}"
else
  BASE_URL="https://github.com/${REPO}/releases/latest/download"
fi

DATA_HOME="${XDG_DATA_HOME:-$HOME/.local/share}"
INSTALL_DIR="${AGENTSLOT_CLI_DIR:-$DATA_HOME/agentslot/cli}"
BIN_DIR="${AGENTSLOT_BIN_DIR:-$HOME/.local/bin}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$OS" in
  darwin|linux) ;;
  *)
    echo "Unsupported operating system: $OS" >&2
    exit 1
    ;;
esac

RAW_ARCH="$(uname -m)"
case "$RAW_ARCH" in
  arm64|aarch64) ARCH="arm64" ;;
  x86_64|amd64)  ARCH="amd64" ;;
  *)
    echo "Unsupported CPU architecture: $RAW_ARCH" >&2
    exit 1
    ;;
esac

ASSET="agentslot-${OS}-${ARCH}.tar.gz"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM

mkdir -p "$INSTALL_DIR" "$BIN_DIR"

# fetch <url> <file> [quiet]: download with a connect timeout and a low-speed cutoff, retry
# up to 5 times with growing backoff, and resume from the partial file.
fetch() {
  fetch_url="$1"
  fetch_out="$2"
  fetch_progress="-sS"
  if [ -z "${3:-}" ] && [ -t 2 ]; then
    fetch_progress="--progress-bar"
  fi
  fetch_try=1
  while :; do
    fetch_rc=0
    if [ -s "$fetch_out" ]; then
      curl -fL $fetch_progress --connect-timeout 15 --speed-limit 1024 --speed-time 20 -C - -o "$fetch_out" "$fetch_url" || fetch_rc=$?
    else
      curl -fL $fetch_progress --connect-timeout 15 --speed-limit 1024 --speed-time 20 -o "$fetch_out" "$fetch_url" || fetch_rc=$?
    fi
    if [ "$fetch_rc" -eq 0 ]; then
      return 0
    fi
    case "$fetch_rc" in
      22|33|36) rm -f "$fetch_out" ;;
    esac
    if [ "$fetch_try" -ge 5 ]; then
      echo "Download failed after 5 attempts (curl exit code $fetch_rc): $fetch_url" >&2
      echo "Check the network and run the install command again." >&2
      return 1
    fi
    fetch_wait=$((fetch_try * 3))
    echo "Download interrupted (curl exit code $fetch_rc); retrying in ${fetch_wait}s (attempt $((fetch_try + 1))/5) ..." >&2
    sleep "$fetch_wait"
    fetch_try=$((fetch_try + 1))
  done
}

echo "Downloading agentslot CLI (${OS}/${ARCH}) from ${BASE_URL} ..."
fetch "${BASE_URL}/${ASSET}" "$TMP_DIR/$ASSET"

fetch "${BASE_URL}/SHA256SUMS" "$TMP_DIR/SHA256SUMS" quiet
EXPECTED="$(awk -v name="$ASSET" '$2 == name {print $1; exit}' "$TMP_DIR/SHA256SUMS")"
if [ -n "$EXPECTED" ]; then
  if command -v sha256sum >/dev/null 2>&1; then
    ACTUAL="$(sha256sum "$TMP_DIR/$ASSET" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    ACTUAL="$(shasum -a 256 "$TMP_DIR/$ASSET" | awk '{print $1}')"
  else
    ACTUAL=""
  fi
  if [ -n "$ACTUAL" ] && [ "$ACTUAL" != "$EXPECTED" ]; then
    echo "SHA-256 verification failed for ${ASSET}; aborting install." >&2
    exit 1
  fi
fi

tar -xzf "$TMP_DIR/$ASSET" -C "$INSTALL_DIR"
chmod 755 "$INSTALL_DIR/agentslot"
ln -sf "$INSTALL_DIR/agentslot" "$BIN_DIR/agentslot"

echo ""
echo "Installed: $BIN_DIR/agentslot"
case ":${PATH:-}:" in
  *":$BIN_DIR:"*) ;;
  *)
    echo ""
    echo "Note: $BIN_DIR is not in your PATH yet. Add it with:"
    echo "  export PATH=\"$BIN_DIR:\$PATH\""
    ;;
esac
echo ""
echo "Next steps:"
echo "  agentslot info                 # Inspect platform endpoints, tiers and protocols"
echo "  agentslot skill install        # Install AgentSlot Skill for Claude Code / Codex / Cursor / OpenCode"
echo "  agentslot auth login           # Sign in via browser device code"
echo "  agentslot doctor               # Verify gateway, token and local coding tools"
