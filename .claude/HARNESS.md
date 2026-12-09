# Harness agen: pilot-order
Versi harness: 1.2 · Pemilik: PO/tech lead (profil Minimal) · Ditinjau: 2026-12-08

## Komponen
- Claude Code (lokal): versi tidak di-pin di repo (sesi interaktif PO). Agen CI jalur `claude`: variable `CLAUDE_CODE_VERSION` = `2.1.337` (di-pin 2026-12-08).
- Pemetaan model (4.2): Reasoning = Opus · Engineering = Sonnet · Lightweight = Haiku (`CLAUDE.md`).
- MCP (`.mcp.json`): tidak ada.
- Subagent: `reviewer` (opus), `security` (opus), `tester` (sonnet); read-only, konteks bersih. Wajib untuk tingkat Besar (G6, v1.17).
- Skill: `logging`.
- Command: `/spec`, `/plan`, `/tasks`, `/test-cases`, `/review-pr`.
- Hook: PostToolUse (Edit|Write) = `.claude/hooks/format.sh` · PreToolUse (Bash) = `.claude/hooks/block-dangerous.sh`.
- Agen CI (`.github/workflows/ai-review.yml`):
  - **Provider aktif: `claude` (variable `AI_REVIEW_PROVIDER=claude`, keputusan PO 2026-12-08 di sesi, setelah saldo DeepSeek habis: HTTP 402).** Claude Code headless, `prompt.md`, `run.sh`, secret `ANTHROPIC_API_KEY`. Routing: haiku untuk dokumen, sonnet untuk kode, opus untuk area berisiko atau diff > 400 baris. Batas per run `--max-turns 60`, `--max-budget-usd 5`. Tool hanya baca (Read/Grep/Glob + `git diff/log/show/grep`).
  - Provider `deepseek` (bawaan workflow bila variable kosong; dipakai 2026-12-04 s.d. 2026-12-08): `prompt-deepseek.md`, `run_deepseek.py`. Klasifikasi keluhan (fitur 004) dan workflow `eval` tetap memakai DeepSeek dan tidak berjalan selama saldo kosong.
  - Kill switch `AI_REVIEW_ENABLED` (selain `true` = mati). Pemilih provider `AI_REVIEW_PROVIDER`.

## Parameter (4.6.1)
| Parameter | Nilai proyek | Status |
|---|---|---|
| Panjang CLAUDE.md | 61 baris | hasil ukur |
| Agen CI DeepSeek: model | `deepseek-v4-pro`; `deepseek-flash` hanya untuk perubahan dokumen di luar area berisiko (`specs/`, `docs/adr/`, standar, `scripts/ci/`, `.claude/`, `.github/`, `CLAUDE.md`). Variable `DEEPSEEK_MODEL` terbatas ke dua model itu dan tidak bisa menurunkan model untuk kode/area berisiko | baseline |
| Agen CI DeepSeek: penalaran | `reasoning_effort` `low` (variable `DEEPSEEK_REASONING_EFFORT`); effort bawaan `high` menghabiskan 16.000 token tanpa jawaban (PR #27) | hasil ukur |
| Batas per run agen CI | 1 panggilan tanpa tool · konteks ≤ 150k karakter (batas keras) · keluaran ≤ 32.000 token termasuk penalaran · retry ≤ 3 · timeout HTTP 240 s · job 30 menit | baseline |
| Pemakaian per run (PR #27) | 34–43K token masuk, 9–12K keluar (sebagian besar penalaran) | hasil ukur |
| Frekuensi | 1 run per commit head PR (concurrency membatalkan run lama) + `/ai-review` oleh OWNER/MEMBER/COLLABORATOR; **tanpa batas harian** (risiko diterima: hanya kolaborator yang bisa memicu; kill switch tersedia) | baseline |
| Batas belanja bulanan per kunci API | Ditetapkan pemilik kunci (PO) di platform DeepSeek (keputusan PO 2026-12-04 di sesi); nilainya tidak dicatat di repo. `DEEPSEEK_API_KEY` dipakai bersama proyek cpit-maps, jadi batas itu berlaku untuk kedua proyek. `ANTHROPIC_API_KEY` (review CI sejak 2026-12-08): batas bulanan diatur PO di Anthropic Console (keputusan PO 2026-12-08 di sesi), nilainya tidak dicatat; selain itu `--max-budget-usd 5` per run | wajib, tanggung jawab PO |
| Anggaran pipeline PR | lint ±35 s, test ±90 s, security ±20 s, review ±2–3 menit (tidak memblokir merge) | hasil ukur |
| Agen CI Claude: catatan run pertama (PR #37) | Model haiku, ±1,5 menit; 3 PERLU PERBAIKAN, 3/3 valid. Claude Code mengabaikan `permissions.allow` di `.claude/settings.json` (workspace belum trusted); `--allowedTools` tetap berlaku. Run pertama melaporkan "shell tidak tersedia", tetapi run di PR #38 berhasil menjalankan `git log`: yang ditolak hanya perintah di luar pola allowlist (mis. `cd …; cat …`), jadi `Bash(git …)` berfungsi. Biaya per run belum diambil dari `claude.json`. Installer `curl … \| bash` tanpa checksum (biner terpasang tetap dijalankan bersama kunci; risiko diterima selama versi di-pin dan sumbernya resmi) | hasil ukur, perlu tindak lanjut |
| Isolasi agen CI | Langkah model `env -i` hanya dengan kunci model; runner kedua provider menolak berjalan bila ada token GitHub (`run_deepseek.py`, `run.sh`); checkout `persist-credentials: false` (model punya tool `Read`; sebelumnya token Actions tersimpan di `.git/config`, temuan agen CI PR #38); jalur `claude`: installer dari jaringan dijalankan di langkah terpisah tanpa secret (`install-claude.sh`, versi terpasang dicek sama dengan pin). Batasnya: ini mencegah kunci bocor saat unduh, tetapi installer yang disusupi tetap bisa menulis `$GITHUB_ENV`/`$GITHUB_PATH` atau biner yang nanti dijalankan bersama kunci; workflow menjalankan skrip review (`run.sh`, `install-claude.sh`, prompt) dari branch PR itu sendiri, jadi PR dari kolaborator bisa mengubah guard dan prompt sebelum langkah yang memegang kunci (PR fork tidak dijalankan). Risiko diterima selama hanya kolaborator yang bisa push; perbaikan penuh: skrip diambil dari branch tujuan; posting di langkah terpisah dengan `GITHUB_TOKEN` (pull-requests: write, contents: read); sensor secret `redact.sh`; komentar bot sendiri tidak dikirim ke model (`discussions.jq`) | wajib |

## Indikator terakhir (metrik bagian 9)
| Indikator | Target | Nilai | Periode |
|---|---|---|---|
| Temuan review agen CI salah | < 30% | Run 3–5 di PR #27, total 12 PERLU PERBAIKAN: 1 salah (`checks: read` dianggap perlu), 1 usang (deskripsi diedit setelah input dikumpulkan), 2 keputusan PO (eval 9.1, batas belanja), 8 valid dan diperbaiki. Salah ≈ 8% (1/12), atau 17% bila yang usang dihitung. Run 7: 1 BLOCKER palsu, karena model membaca `‹‹‹` hasil netralisasi di diff sebagai kode asli (prompt kini menjelaskannya) | PR #27 |
| Temuan subagent salah (proxy) | < 30% | 0/14 (fitur 002–003) | pilot |
| Biaya per tugas yang diterima | turun/stabil | Tidak terukur (token CI dicatat per run di ringkasan job; sesi lokal tidak) | — |
| Rework PR agen | < 30% | Belum dihitung | — |

## Changelog
| Versi | Tanggal | Perubahan | Eval (9.1) |
|---|---|---|---|
| 1.2 | 2026-12-08 | Review CI dialihkan ke provider `claude` (repo variable `AI_REVIEW_PROVIDER`, `CLAUDE_CODE_VERSION` 2.1.337, secret `ANTHROPIC_API_KEY`). Alasan: saldo DeepSeek habis. Keputusan PO di sesi; hanya review CI, fitur 004 tetap DeepSeek | Smoke: 1 review nyata di PR #37 (3/3 temuan valid). Installer Claude Code dipindah ke langkah tanpa secret + guard token GitHub di `run.sh` (temuan agen CI PR #38); +7 test (`test_claude_scripts.py`, termasuk installer palsu tanpa jaringan; total 34); checkout `persist-credentials: false`. Uji mutasi guard: awalnya ditolak classifier mode otomatis (mematikan guard keamanan); setelah PO mengizinkan di sesi (2026-12-09), agen menjalankannya: guard dimatikan → `test_refuses_when_github_token_present` merah untuk setiap variabel token; dipulihkan → hijau. Eval penuh 9.1 belum; akurasi diukur dari review PR berikutnya |
| 1.1 | 2026-12-04 | Agen review CI diaktifkan dengan DeepSeek. Isinya: provider bawaan `deepseek`, routing area berisiko, `reasoning_effort` low, batas keras konteks, filter komentar bot, dan sensor `sk-…` (PR #27) | Smoke: 27 test unit + uji mutasi; 7 review nyata di PR #27. **Eval penuh 9.1 belum dijalankan; risiko diterima PO (2026-12-04, di sesi)**. Akurasi diukur dari review PR berikutnya (target salah < 30%) |
| 1.0 | 2026-12-04 | Versi awal (didokumentasikan retroaktif): CLAUDE.md, subagent, command, skill logging, hook, agen CI Claude nonaktif | Tidak ada (pilot fitur 001–003 sebagai eval praktis) |
