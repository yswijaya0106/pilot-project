#!/usr/bin/env bash
# Standar G3 / 12.7: format file Go yang baru diedit. Input: JSON tool call di stdin.
file="$(jq -r '.tool_input.file_path // ""')"
case "$file" in
  *.go)
    gofmt -w "$file" || exit 1
    # vet paket yang berubah; pesan error dikirim ke agen agar diperbaiki
    if [ -f go.mod ]; then
      go vet "./$(dirname "${file#"$PWD"/}")/..." 1>&2 || exit 2
    fi
    ;;
esac
exit 0
