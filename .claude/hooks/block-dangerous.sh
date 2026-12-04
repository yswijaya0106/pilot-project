#!/usr/bin/env bash
# Standar §8 / 12.7: blokir perintah berisiko. Input: JSON tool call di stdin. Exit 2 = blokir.
cmd="$(jq -r '.tool_input.command // ""')"
if printf '%s' "$cmd" | grep -Eq 'git push.*(--force|-f\b)|git push origin main|gh pr merge|rm -rf (/|~|\.)( |$)|curl[^|]*\| *(ba)?sh'; then
  echo "Diblokir oleh standar §8: perintah berisiko. Minta manusia menjalankannya bila memang perlu." >&2
  exit 2
fi
exit 0
