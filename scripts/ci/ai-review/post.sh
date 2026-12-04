#!/usr/bin/env bash
# Posting satu komentar review per commit head; dijalankan ulang = diperbarui (standar 4.1 Keluaran).
set -euo pipefail
out=build/ai-review
: "${PR:?}"
head_sha=$(cat "$out/head_sha")
marker="<!-- ai-review:$head_sha -->"

# Sensor pola secret umum sebelum diposting (standar 8, agen di CI butir 3).
sed -E 's/(sk-ant-[A-Za-z0-9_-]{8})[A-Za-z0-9_-]+/\1[DISENSOR]/g; s/(gh[pousr]_[A-Za-z0-9]{4})[A-Za-z0-9]+/\1[DISENSOR]/g' \
  "$out/review.md" > "$out/review.safe.md"
body="$(printf '%s\n\n%s\n\n_Review otomatis untuk %s. Masukan, bukan approval (standar 4.1)._' "$marker" "$(cat "$out/review.safe.md")" "${head_sha:0:7}")"

repo="$GITHUB_REPOSITORY"
existing=$(gh api "repos/$repo/issues/$PR/comments" --paginate --jq ".[] | select(.body | contains(\"$marker\")) | .id" | head -1)
if [ -n "$existing" ]; then
  gh api -X PATCH "repos/$repo/issues/comments/$existing" -f body="$body" >/dev/null
else
  gh pr comment "$PR" --body "$body" >/dev/null
fi
echo "review diposting untuk ${head_sha:0:7}"
