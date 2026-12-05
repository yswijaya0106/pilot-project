# Harness agen: pilot-order
Versi harness: 1.1 · Pemilik: PO/tech lead (profil Minimal) · Ditinjau: 2026-12-04

## Komponen
- Claude Code (lokal): versi tidak di-pin di repo (sesi interaktif PO). Agen CI jalur `claude`: variable `CLAUDE_CODE_VERSION` (wajib di-pin bila dipakai).
- Pemetaan model (4.2): Reasoning = Opus · Engineering = Sonnet · Lightweight = Haiku (`CLAUDE.md`).
- MCP (`.mcp.json`): tidak ada.
- Subagent: `reviewer` (opus), `security` (opus), `tester` (sonnet); read-only, konteks bersih. Wajib untuk tingkat Besar (G6, v1.17).
- Skill: `logging`.
- Command: `/spec`, `/plan`, `/tasks`, `/test-cases`, `/review-pr`.
- Hook: PostToolUse (Edit|Write) = `.claude/hooks/format.sh` · PreToolUse (Bash) = `.claude/hooks/block-dangerous.sh`.
- Agen CI (`.github/workflows/ai-review.yml`):
  - **Provider `deepseek` (bawaan, keputusan PO 2026-12-04 di sesi).** Prompt `scripts/ci/ai-review/prompt-deepseek.md`, runner `run_deepseek.py`.
  - Provider `claude` (alternatif): `prompt.md`, `run.sh`.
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
| Batas belanja bulanan per kunci API | Ditetapkan pemilik kunci (PO) di platform DeepSeek (keputusan PO 2026-12-04 di sesi); nilainya tidak dicatat di repo. `DEEPSEEK_API_KEY` dipakai bersama proyek cpit-maps, jadi batas itu berlaku untuk kedua proyek | wajib, tanggung jawab PO |
| Anggaran pipeline PR | lint ±35 s, test ±90 s, security ±20 s, review ±2–3 menit (tidak memblokir merge) | hasil ukur |
| Isolasi agen CI | Langkah model `env -i` hanya dengan kunci model; runner menolak berjalan bila ada token GitHub; posting di langkah terpisah dengan `GITHUB_TOKEN` (pull-requests: write, contents: read); sensor secret `redact.sh`; komentar bot sendiri tidak dikirim ke model (`discussions.jq`) | wajib |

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
| 1.1 | 2026-12-04 | Agen review CI diaktifkan dengan DeepSeek. Isinya: provider bawaan `deepseek`, routing area berisiko, `reasoning_effort` low, batas keras konteks, filter komentar bot, dan sensor `sk-…` (PR #27) | Smoke: 27 test unit + uji mutasi; 7 review nyata di PR #27. **Eval penuh 9.1 belum dijalankan; risiko diterima PO (2026-12-04, di sesi)**. Akurasi diukur dari review PR berikutnya (target salah < 30%) |
| 1.0 | 2026-12-04 | Versi awal (didokumentasikan retroaktif): CLAUDE.md, subagent, command, skill logging, hook, agen CI Claude nonaktif | Tidak ada (pilot fitur 001–003 sebagai eval praktis) |
