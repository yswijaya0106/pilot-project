#!/usr/bin/env bash
# Jalankan Claude Code headless, read-only, tanpa secret selain kunci model (standar 4.1, 8, 12.10).
set -euo pipefail
out=build/ai-review
: "${ANTHROPIC_API_KEY:?secret ANTHROPIC_API_KEY belum diset}"
# Lingkungan ini hanya boleh memegang kunci model (sama dengan run_deepseek.py).
for v in GITHUB_TOKEN GH_TOKEN ACTIONS_RUNTIME_TOKEN ACTIONS_ID_TOKEN_REQUEST_TOKEN; do
  if [ -n "${!v:-}" ]; then echo "menolak berjalan: $v ada di environment" >&2; exit 1; fi
done
# Claude Code dipasang di langkah sebelumnya tanpa secret (install-claude.sh).
command -v claude >/dev/null || { echo "claude tidak ditemukan; langkah pemasangan belum berjalan" >&2; exit 1; }

# Routing model sederhana (standar 4.2): path berisiko atau diff besar -> berat; hanya dokumen -> ringan.
lines=$(wc -l < "$out/diff.patch")
if grep -Eq '^\+\+\+ b/(internal/(payment|order)|migrations|\.github)/' "$out/diff.patch" || [ "$lines" -gt 400 ]; then
  model="${AI_REVIEW_MODEL_HEAVY:-opus}"
elif ! grep -Eq '^\+\+\+ b/.*\.(go|sql|ya?ml)$' "$out/diff.patch"; then
  model="${AI_REVIEW_MODEL_LIGHT:-haiku}"
else
  model="${AI_REVIEW_MODEL:-sonnet}"
fi
echo "model: $model (diff $lines baris)"

{ cat scripts/ci/ai-review/prompt.md; echo; echo "Model run ini: $model"; } > "$out/prompt.txt"

env -i HOME="$HOME" PATH="$PATH" ANTHROPIC_API_KEY="$ANTHROPIC_API_KEY" DISABLE_AUTOUPDATER=1 \
  claude -p --model "$model" --max-turns 60 --max-budget-usd 5 \
    --output-format json --no-session-persistence --permission-mode dontAsk \
    --disallowedTools Edit Write NotebookEdit WebFetch WebSearch \
    --allowedTools "Read" "Grep" "Glob" "Bash(git diff *)" "Bash(git log *)" "Bash(git show *)" "Bash(git grep *)" \
  < "$out/prompt.txt" > "$out/claude.json"

jq -r '.result // empty' "$out/claude.json" > "$out/review.md"
test -s "$out/review.md" || { echo "model tidak menghasilkan review" >&2; exit 1; }
