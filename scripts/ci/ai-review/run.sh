#!/usr/bin/env bash
# Jalankan Claude Code headless, read-only, tanpa secret selain kunci model (standar 4.1, 8, 12.10).
set -euo pipefail
out=build/ai-review
: "${ANTHROPIC_API_KEY:?secret ANTHROPIC_API_KEY belum diset}"
: "${CLAUDE_CODE_VERSION:?repository variable CLAUDE_CODE_VERSION belum diset (versi wajib di-pin)}"

curl -fsSL https://claude.ai/install.sh | bash -s "$CLAUDE_CODE_VERSION"
export PATH="$HOME/.local/bin:$PATH"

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

env -i HOME="$HOME" PATH="$PATH" ANTHROPIC_API_KEY="$ANTHROPIC_API_KEY" \
  claude -p --model "$model" --max-turns 60 --max-budget-usd 5 \
    --output-format json --no-session-persistence --permission-mode dontAsk \
    --disallowedTools Edit Write NotebookEdit WebFetch WebSearch \
    --allowedTools "Read" "Grep" "Glob" "Bash(git diff *)" "Bash(git log *)" "Bash(git show *)" "Bash(git grep *)" \
  < "$out/prompt.txt" > "$out/claude.json"

jq -r '.result // empty' "$out/claude.json" > "$out/review.md"
test -s "$out/review.md" || { echo "model tidak menghasilkan review" >&2; exit 1; }
