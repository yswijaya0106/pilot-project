# Log pengukuran pilot

Protokol: `docs/pilot/PROTOKOL.md`. Waktu dalam WIB. Token/biaya hanya dari sumber terukur.

## Langkah

| # | Tanggal | Mulai | Selesai | Fase / langkah | Pelaksana (model) | Artefak | Hasil | Token/biaya |
|---|---|---|---|---|---|---|---|---|
| 1 | 2026-12-04 | 09:20 | 09:30 | Kickoff: pertanyaan blocking (11.0 langkah 2) | Agen (Opus) + PO | 4 pertanyaan: domain, stack, cakupan, agen CI | Dijawab PO; semua memakai usulan default | tidak terukur |
| 2 | 2026-12-04 | 09:30 | 09:31 | Inisialisasi repo + proteksi `main` | Agen (Opus) | README, .gitignore, branch protection | Selesai | tidak terukur |
| 3 | 2026-12-04 | 09:31 | 09:35 | Fase 0: fondasi (11.1) | Agen (Opus) | CLAUDE.md, constitution, settings + hooks, 3 subagent, skill logging, 5 slash command, .mcp.json, CI, agen review (nonaktif), template PR, ADR 0001, protokol pilot | PR fase 0 menunggu review PO | tidak terukur |

## Friksi standar

Aturan yang ambigu, bertentangan, atau terlalu berat saat diterapkan. Diusulkan masuk log evaluasi standar (12.20).

| # | Bagian standar | Friksi | Penanganan di pilot | Usulan untuk standar |
|---|---|---|---|---|
| F1 | 12.14 Minimal, G6 | Tim satu orang: "≥ 1 reviewer manusia selain penulis" tidak bisa dipenuhi, dan GitHub tidak mengizinkan approve PR sendiri | Approval wajib = 0; review manusia oleh PO sebagai pemilik repo + subagent reviewer | Tambah ketentuan tim satu orang: review oleh subagent reviewer + PO, ditandai di PR |
| F2 | 12.10 | Template job agen review hanya untuk GitLab; padanan GitHub harus ditulis sendiri | Ditulis `ai-review.yml` + 3 skrip | Tambahkan template GitHub Actions setara 12.10 |
| F3 | 12.1, Fase 0 | Template `CLAUDE.md` mengasumsikan perintah build/test sudah ada; di fase 0 belum ada kode | Perintah ditandai "dibuat di walking skeleton fitur 001" | Catatan di 12.1 untuk proyek baru |
| F4 | 7, G3–G5 | CI fase 0 tidak punya kode untuk diuji | Langkah Go bersyarat `hashFiles('go.mod')` | Tidak perlu aturan baru; contoh di 11.1 |
| F5 | 8, 12.10 | Versi Claude Code wajib di-pin, tetapi tidak ada sumber versi yang ditetapkan | Repository variable `CLAUDE_CODE_VERSION`, job gagal bila kosong | Sebut sumber versi (mis. versi yang lulus eval 9.1) |
| F6 | 8 | Repo publik tidak dibahas (identitas commit, data di issue/PR) | Identitas commit memakai alamat noreply; aturan "repo publik" di CLAUDE.md | Tambah butir repo publik di guardrail 8 |
