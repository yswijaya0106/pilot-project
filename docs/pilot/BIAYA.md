# Biaya agen coding per tugas

Bagian ini menutup celah "biaya agen belum pernah diukur" dari ringkasan pilot. Permintaannya datang dari sesi standar dan disetujui PO di sesi pada 2026-12-09.

## Metode

- **Sumber.** Data diambil dari field `usage` di transkrip lokal Claude Code (`~/.claude/projects/<proyek>/<sesi>.jsonl`). Sesi utama dan subagent (`<sesi>/subagents/*.jsonl`) dihitung semuanya. Setiap respons model dihitung sekali (dedup per `message.id` + `requestId`).
- **Jendela tugas.** Batasnya adalah timestamp merge PR di GitHub (UTC): sebuah tugas dimulai saat PR sebelumnya di-merge dan berakhir saat PR-nya sendiri di-merge.
- **Harga.** Dipakai harga daftar API Anthropic per 1 juta token (skill `claude-api`, cache 2026-11-03):
  - Opus 5.5: input $4, output $20, cache read $0,20.
  - Sonnet 5.5: input $2, output $10, cache read $0,10.
  - Haiku 5.5: input $0,10, output $0,50, cache read $0,01.

  Cache write dihitung 1,25× harga input untuk TTL 5 menit dan 2× untuk TTL 1 jam.
- **Skrip.** `scripts/pilot/biaya_sesi.py <path transkrip tanpa .jsonl>`. Jendela tugas ditulis di dalam skrip.

**Ini perkiraan setara harga API, bukan tagihan.** Sesi lokal berjalan di paket langganan PO, jadi biaya sebenarnya berbeda. Gunanya untuk membandingkan antar-tugas dan untuk memvalidasi aturan biaya standar (1.4 A13).

## Tabel biaya

Semua tugas dikerjakan dengan Opus 5.5. Kolom "Subagent" berisi review `security`/`reviewer`.

| Tanggal (WIB) | Tugas / PR | Permintaan (utama + subagent) | Token output | Cache read | Cache write | USD utama | USD subagent | **USD total** |
|---|---|---|---|---|---|---|---|---|
| 2026-12-06 | 004 dokumen: spec, plan, ADR, kontrak, TC, tasks (#28, #29) | 97 + 15 | 167 rb | 64,3 jt | 1,49 jt | 26,59 | 0,91 | **27,50** |
| 2026-12-06 | 004 T1 + perbaikan test flaky (#30, #31) | 20 + 0 | 19 rb | 15,4 jt | 0,03 jt | 3,69 | — | **3,69** |
| 2026-12-07 | 004 T2 kirim keluhan (#32) | 23 + 15 | 54 rb | 18,7 jt | 0,89 jt | 10,85 | 0,88 | **11,73** |
| 2026-12-07 | 004 T3 klien DeepSeek + worker (#33) | 38 + 10 | 92 rb | 34,0 jt | 0,16 jt | 8,96 | 0,71 | **9,67** |
| 2026-12-07 | 004 T4 set eval + runner (#34) | 90 + 12 | 96 rb | 23,8 jt | 0,23 jt | 7,44 | 0,86 | **8,29** |
| 2026-12-07 | 004 T5 load test + runbook + UAT (#35) | 66 + 21 | 81 rb | 13,4 jt | 0,21 jt | 4,32 | 1,30 | **5,63** |
| 2026-12-07–08 | Fix kunci migrasi (#36) | 17 + 0 | 17 rb | 3,6 jt | 0,28 jt | 3,17 | — | **3,17** |
| 2026-12-08–09 | Ringkasan 004, harness v1.2, fix test (#37, #38, #39), dan PR ini; masih berjalan | 115+ | 86 rb+ | 16,6 jt+ | 0,63 jt+ | ≥ 10,36 | — | **≥ 10,36** |
| | **Fitur 004 (#28–#35)** | | | | | 61,85 | 4,66 | **66,51** |

Tidak termasuk:
- token DeepSeek untuk eval dan agen review CI (tercatat per run di ringkasan job);
- token review Claude di CI (belum dibaca dari `claude.json`, HARNESS 1.2).

## Pengamatan

1. **Cache read mendominasi.** Konteks sesi utama sudah ratusan ribu token, dan setiap permintaan membacanya ulang. Contohnya T3: 34 juta token cache read dari 38 permintaan, sekitar 0,9 juta per permintaan. Biaya hampir tidak bergantung pada ukuran perubahan kode, tetapi pada **panjang konteks × jumlah permintaan**. Implikasi untuk standar: sesi baru per tugas, atau kompaksi lebih awal, kemungkinan jauh lebih murah daripada satu sesi panjang untuk banyak tugas. Ini belum diukur dengan pembanding.
2. **Tugas dokumen paling mahal** ($27,50). Penyebabnya: 4 putaran gerbang, 2 putaran revisi atas review agen CI, dan pembacaan dokumentasi penyedia dalam konteks yang sudah besar.
3. **Subagent review murah dan sepadan.** Total $0,71–1,30 per tugas: 7–23% dari biaya tugas kode (T2–T5), dan 3,3% untuk tugas dokumen. Subagent menemukan 3 BLOCKER dan 23 PERLU PERBAIKAN di fitur 004, karena konteksnya bersih dan kecil.
4. **Batas jendela tidak presisi.** Jendela yang melewati malam (#31, #36) ikut memuat percakapan lain di sesi yang sama. Sebaliknya, kerja di tugas berikutnya yang dimulai sebelum merge (T1 lokal di atas #28) tercatat di jendela tugas sebelumnya. Angka per tugas ±1 tugas tetangga; total fitur lebih bisa diandalkan.

## Mencatat tugas berikutnya

Setelah setiap PR di-merge, tambahkan baris dengan langkah berikut:
1. Tambahkan jendelanya ke `WINDOWS` di skrip.
2. Jalankan skrip.
3. Salin angkanya ke tabel di atas.

Bila perhitungannya berubah (harga atau metode), catat di bagian Metode.
