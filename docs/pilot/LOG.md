# Log pengukuran pilot

Protokol: `docs/pilot/PROTOKOL.md`. Waktu dalam WIB, diambil dari jam sistem (`date`), bukan perkiraan. Token/biaya hanya dari sumber terukur. Koreksi 09:43: jam langkah 10–11 semula ditulis tanpa `date` dan lebih maju dari jam nyata.

## Langkah

| # | Tanggal | Mulai | Selesai | Fase / langkah | Pelaksana (model) | Artefak | Hasil | Token/biaya |
|---|---|---|---|---|---|---|---|---|
| 1 | 2026-12-04 | 09:20 | 09:30 | Kickoff: pertanyaan blocking (11.0 langkah 2) | Agen (Opus) + PO | 4 pertanyaan: domain, stack, cakupan, agen CI | Dijawab PO; semua memakai usulan default | tidak terukur |
| 2 | 2026-12-04 | 09:30 | 09:31 | Inisialisasi repo + proteksi `main` | Agen (Opus) | README, .gitignore, branch protection | Selesai | tidak terukur |
| 3 | 2026-12-04 | 09:31 | 09:35 | Fase 0: fondasi (11.1) | Agen (Opus) | CLAUDE.md, constitution, settings + hooks, 3 subagent, skill logging, 5 slash command, .mcp.json, CI, agen review (nonaktif), template PR, ADR 0001, protokol pilot | PR fase 0 menunggu review PO | tidak terukur |
| 4 | 2026-12-04 | 09:35 | 09:36 | CI pertama PR #1 + status check wajib | CI + agen (Opus) | lint/test/security lulus; `review` dilewati (nonaktif); 3 check dijadikan wajib di `main` | Selesai | — |
| 5 | 2026-12-04 | 09:35 | 09:37 | Kickoff paket A–H (11.0) | Agen (Opus) | docs/kickoff.md (90 baris): 7 BR, 5 fitur, 6 asumsi, 3 pertanyaan non-blocking | Menunggu konfirmasi asumsi S3–S6 | tidak terukur |
| 6 | 2026-12-04 | 09:36 | 09:37 | Fase 1–2: spec 001 (template 12.3) | Agen (Opus) | spec.md (59 baris): 6 REQ, 11 AC, 3 default `[NEEDS CLARIFICATION]` | Menunggu G1 (PO) | tidak terukur |
| 7 | 2026-12-04 | 09:37 | 09:37 | Fase 3: plan 001 + kontrak (template 12.4) | Agen (Opus) | plan.md (86 baris), contracts/catalog.yaml (OpenAPI 3.1, 4 path) | Draf; menunggu G1 lalu review tech lead | tidak terukur |
| 8 | 2026-12-04 | 09:37 | 09:40 | G1 spec 001 + merge PR #1 | PO | Spec disetujui dengan 3 default; PR #1 di-merge | Waktu tunggu gerbang ±3 menit | — |
| 9 | 2026-12-04 | 09:40 | 09:41 | Pemulihan: PR #2 ter-merge ke base `feat/000-fondasi`, bukan `main` | Agen (Opus) | Branch 001 disinkronkan (merge `origin/main`); PR baru langsung ke `main` | Dokumen 001 belum di `main` sampai PR baru di-merge | tidak terukur |
| 10 | 2026-12-04 | 09:41 | 09:42 | Fase 4: test-cases + tasks (7.4, 12.16, 12.5) | Agen (Opus) | test-cases.md: 19 TC (9 Auto-Unit, 9 Auto-API, 1 campuran); tasks.md: 5 tugas, 1 PR per tugas | Menunggu G2 dan review plan | tidak terukur |
| 11 | 2026-12-04 | 09:42 | 09:43 | Review plan + G2 | PO / tech lead | Plan dan 4 dependency disetujui; 19 TC + 5 tugas disetujui; alur 1 PR per tugas | Waktu tunggu gerbang ±1 menit; dua gerbang dalam satu putaran | — |
| 12 | 2026-12-04 | 09:43 | 09:49 | Merge PR #3 (dokumen 001 ke `main`) | PO | PR #3 di-merge | Waktu tunggu ±6 menit, termasuk klarifikasi bahwa agen tidak boleh merge (P6) | — |
| 13 | 2026-12-04 | 09:44 | 09:47 | T1 walking skeleton (fase 5–6) | Agen (Opus) | 11 test merah (commit a3bcd03) → implementasi hijau (da195c7); 1 bug redaksi log ditemukan lewat test baru; 4 temuan golangci-lint + 1 kompleksitas diperbaiki | Test hijau (`-race`), lint 0 issue, coverage 85,5%; binary diuji: /healthz 200, SIGTERM exit 0 | tidak terukur |
| 14 | 2026-12-04 | 09:50 | 09:50 | PR T1 dibuka ke `main` | Agen (Opus) | PR T1 | Menunggu review PO; T2 dimulai setelah T1 di-merge | — |
| 15 | 2026-12-04 | 09:52 | 09:53 | G5 gagal di CI PR T1: govulncheck menemukan 6 kerentanan standard library Go 1.27.1 (mis. GO-2026-6859, GO-2026-6617) | CI + agen (Opus) | `go.mod` dinaikkan ke go 1.27.4 | govulncheck lokal: tidak ada kerentanan; test hijau. Bukti gerbang G5 bekerja sebelum merge | tidak terukur |
| 16 | 2026-12-04 | 09:53 | 09:55 | Merge PR #4 (T1) | PO | PR #4 di-merge | Waktu tunggu ±2 menit setelah CI hijau | — |
| 17 | 2026-12-04 | 09:55 | 10:02 | T2 middleware HTTP (fase 5–6) | Agen (Opus) | 13 test merah (adbf0da) → hijau; apperr, trace, access log, recover, timeout, metrik, `/metrics`; kontrak +`UNAVAILABLE` 503 | Lint 0 issue, test hijau (`-race`), coverage 90,6%, govulncheck bersih; 1 cacat desain (route template hilang karena salinan request) ditemukan saat membaca ulang sebelum test dijalankan dan ditangkap TC-001-14 | tidak terukur |
| 18 | 2026-12-04 | 10:04 | 10:04 | Merge PR #5 (T2) | PO | PR #5 di-merge tanpa komentar; 3 keputusan yang diminta (kontrak `UNAVAILABLE`, `/metrics` publik, `client.id` ditunda) dianggap disetujui lewat merge | Lihat F13 | — |
| 19 | 2026-12-04 | 10:04 | 10:11 | T3 platform DB (fase 5–6) | Agen (Opus) | Cluster PostgreSQL 18 sementara di scratchpad (CI: 17); 8 test merah (4d3b5df) → hijau; pool + timeout, migrasi berurutan dengan advisory lock dan rollback, migrasi 0001, `/readyz`; 3 test tambahan (rollback, file kosong, gagal cepat) setelah coverage turun | Lint 0 issue, test hijau (`-race`); test shutdown flaky 3/30 → akar masalah di klien test (koneksi baru tanpa request menahan Shutdown 5 s) → 100/100 lulus; test DB 30/30; coverage 88,5% (`-coverpkg`); govulncheck bersih | tidak terukur |
| 20 | 2026-12-04 | 10:13 | 10:20 | Merge PR #6 (T3) | PO | PR #6 di-merge; dua checkbox keputusan tetap kosong | F13 terulang walau keputusan sudah berupa checkbox | — |
| 21 | 2026-12-04 | 10:21 | 10:25 | T4 modul katalog (fase 5–6) | Agen (Opus) | 21 test merah (24b95af; TC-001-9 diperkuat setelah lolos terhadap stub) → hijau; cursor keyset, repository 1 query, handler, contract test kin-openapi, rute di `cmd/api` | Lint 0 issue, test hijau (`-race`, 20× berulang), coverage 89,7%, govulncheck bersih; EXPLAIN 1.000 produk: index parsial, 0,06 ms; cacat kontrak OpenAPI sejak PR #2 ditemukan contract test | tidak terukur |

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
| F7 | 2, G1 → fase 3 | Plan seharusnya disusun setelah G1, tetapi dengan agen menunggu G1 dulu menambah satu putaran tunggu | Plan disusun sebagai draf "menunggu G1" dalam PR yang sama | Izinkan spec + draf plan dalam satu PR untuk tingkat Sedang; plan tidak boleh di-merge sebelum G1 |
| F8 | 12.3 | Template spec tidak punya tempat untuk pekerjaan teknis non-fitur (walking skeleton) | Ditulis di tujuan spec 001 dan sebagai komponen di plan | Tambah baris "Pekerjaan pendukung" di template plan 12.4 |
| F9 | G1, 10 DoR, 12.3 | DoR mensyaratkan tanpa `[NEEDS CLARIFICATION]`, tetapi 11.0 menganjurkan default untuk butir non-blocking; tidak jelas apakah default yang belum dikonfirmasi memblokir G1 | Default ditulis eksplisit; PO mengonfirmasi saat G1 | Bedakan `[NEEDS CLARIFICATION]` (blocking) dan `[DEFAULT]` (non-blocking, dikonfirmasi saat G1) |
| F10 | 6.1, P5 | PR bertumpuk (base = branch PR sebelumnya) ter-merge ke base lama setelah PR induk masuk `main`; isinya tidak sampai ke `main` tanpa terlihat | PR baru langsung ke `main`; aturan di CLAUDE.md: PR selalu ke `main`, tunggu merge sebelum PR berikutnya | Tambah di 6.1: PR bertumpuk wajib diganti base-nya ke branch integrasi sebelum di-merge, atau hindari |
| F11 | P6, 12.14 Minimal | Dalam tim satu orang, PO meminta agen me-merge; standar melarangnya dan hook memblokir `gh pr merge`. Satu putaran klarifikasi tambahan | Agen menolak dan menjelaskan; PO merge sendiri | Sebut di 12.14 bahwa pada profil Minimal pun merge tetap tindakan manusia, dan jelaskan alasannya di CLAUDE.md template |
| F12 | P5, 6.1 | "1 PR per tugas, berurutan" membuat agen menganggur menunggu merge karena tugas berikutnya bergantung pada tugas sebelumnya | Agen menunggu (aturan F10 dipatuhi) | Izinkan branch lokal berantai asal setiap PR menuju `main` dan dibuka hanya setelah PR sebelumnya di-merge |
| F13 | 12.9, G6 | PR berisi "keputusan yang diminta" di-merge tanpa komentar; tidak jelas apakah keputusan itu disetujui atau terlewat. Terulang di PR #6 walau sudah berupa checkbox | Dicatat sebagai disetujui lewat merge | Keputusan yang diminta dijadikan checkbox wajib di template PR; CI atau reviewer menolak merge bila belum dicentang |
| F14 | 7.2 Coverage | Cara mengukur coverage tidak ditetapkan: per paket = 76,6%, lintas paket (`-coverpkg=./...`) = 88,5% untuk kode yang sama | Dipakai `-coverpkg=./...` di Makefile dan CI | Tetapkan metode pengukuran (lintas paket, helper test dikecualikan) dan alat diff coverage |
| F15 | Fase 3, G2 | Kontrak OpenAPI berisi YAML yang tidak valid secara skema (koma di deskripsi flow mapping) dan lolos G1, review plan, dan 3 PR karena tidak ada validasi otomatis sampai contract test di T4 | Diperbaiki saat T4; contract test kini memvalidasi dokumen kontrak | Validasi kontrak (OpenAPI lint) otomatis di CI sejak kontrak pertama kali ditulis di fase 3 |
