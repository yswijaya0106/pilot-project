#!/usr/bin/env bash
# Pasang Claude Code versi yang di-pin, di langkah TANPA secret (installer diunduh dari jaringan).
set -euo pipefail
: "${CLAUDE_CODE_VERSION:?repository variable CLAUDE_CODE_VERSION belum diset (versi wajib di-pin)}"
case "$CLAUDE_CODE_VERSION" in
  *[!0-9.]*) echo "CLAUDE_CODE_VERSION harus berupa versi (angka dan titik)" >&2; exit 1 ;;
esac
curl -fsSL https://claude.ai/install.sh | bash -s "$CLAUDE_CODE_VERSION"
"$HOME/.local/bin/claude" --version | grep -qF "$CLAUDE_CODE_VERSION" || { echo "versi Claude Code terpasang tidak sama dengan pin" >&2; exit 1; }
echo "$HOME/.local/bin" >> "$GITHUB_PATH"
