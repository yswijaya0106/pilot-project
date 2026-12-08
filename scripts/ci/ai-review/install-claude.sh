#!/usr/bin/env bash
# Pasang Claude Code versi yang di-pin, di langkah TANPA secret (installer diunduh dari jaringan).
set -euo pipefail
: "${CLAUDE_CODE_VERSION:?repository variable CLAUDE_CODE_VERSION belum diset (versi wajib di-pin)}"
[[ "$CLAUDE_CODE_VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "CLAUDE_CODE_VERSION harus berupa versi X.Y.Z" >&2; exit 1; }
curl -fsSL --connect-timeout 10 --max-time 120 --retry 2 https://claude.ai/install.sh | bash -s "$CLAUDE_CODE_VERSION"
installed=$("$HOME/.local/bin/claude" --version | grep -oE '^[0-9]+\.[0-9]+\.[0-9]+')
[ "$installed" = "$CLAUDE_CODE_VERSION" ] || { echo "versi Claude Code terpasang tidak sama dengan pin" >&2; exit 1; }
echo "$HOME/.local/bin" >> "$GITHUB_PATH"
