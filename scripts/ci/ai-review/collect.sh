#!/usr/bin/env bash
# Kumpulkan input review sebagai teks di build/ai-review/ (standar 4.1 Isolasi: kode PR tidak dijalankan di sini).
set -euo pipefail
out=build/ai-review; mkdir -p "$out"
: "${PR:?PR wajib diisi}"

gh pr view "$PR" --json number,title,body,author,baseRefName,headRefName,headRefOid,isDraft > "$out/pr.json"
head_sha=$(jq -r .headRefOid "$out/pr.json"); base=$(jq -r .baseRefName "$out/pr.json")
git fetch -q origin "+refs/heads/$base:refs/remotes/origin/$base" "$head_sha"  # base eksplisit, tidak basi
git checkout -q "$head_sha"

jq -r '"# PR #\(.number): \(.title)\nPenulis: \(.author.login) · \(.headRefName) → \(.baseRefName)\n\n\(.body // "")"' "$out/pr.json" > "$out/mr.md"
git diff "origin/$base...$head_sha" > "$out/diff.patch"
git diff --stat "origin/$base...$head_sha" > "$out/changes.txt"
gh pr view "$PR" --comments --json comments | jq -r -f scripts/ci/ai-review/discussions.jq > "$out/discussions.md" || true
# Hasil test tidak dijalankan ulang di job ini; agen diminta menyatakan bila tidak tersedia.
gh pr checks "$PR" > "$out/quality.md" 2>&1 || true
echo "$head_sha" > "$out/head_sha"
if [ -n "${GITHUB_EVENT_PATH:-}" ] && jq -e '.comment' "$GITHUB_EVENT_PATH" >/dev/null 2>&1; then
  jq -r '.comment.body' "$GITHUB_EVENT_PATH" > "$out/trigger_comment.md"
fi
wc -l "$out"/*
