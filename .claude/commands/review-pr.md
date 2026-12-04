Review PR #$ARGUMENTS memakai prompt di scripts/ci/ai-review/prompt.md (versi lokal standar 4.1).
- Ambil diff dan diskusi dengan `gh pr diff $ARGUMENTS` dan `gh pr view $ARGUMENTS --comments`; jalankan `make test` untuk hasil test.
- Susun draf review saja. Jangan memposting komentar sebelum diminta.
