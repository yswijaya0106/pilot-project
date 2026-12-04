# Ringkasan pilot — fitur 002 Keranjang & checkout (tingkat Besar)

Rollout tahap 1 standar v1.14 (9.1): dry-run fitur Besar selesai pada 2026-12-04. **Sumber waktu: timestamp commit git dan PR GitHub** (bukan log tulisan agen; lihat F19). Token/biaya tidak terukur.

## Hasil utama dan perbandingan dengan fitur 001

| | Fitur 001 (Sedang) | Fitur 002 (Besar) |
|---|---|---|
| Waktu dinding (spec → PR terakhir merge) | 1 j 49 m | 2 j 52 m, termasuk jeda 1 j 42 m di tengah tugas agen (T1); **±1 j 10 m tanpa jeda** |
| Kerja agen (perkiraan dari commit) | ±44 m | ±39 m (tanpa jeda T1) |
| Tunggu gerbang manusia | ±65 m | **±41 m** |
| PR | 8 (1 salah base) | 6 (0 salah base) |
| Kode produksi | 1.087 baris Go | 1.114 baris Go modul baru + 75 baris platform + 80 baris SQL |
| Test | 1.397 baris | 1.426 baris (proyek total 3.023 baris test, 104 fungsi) |
| Test case otomatis | 19/19 | **31/31** (termasuk 3 uji konkurensi nyata) |
| Coverage | 89,7% | 89,3% |
| NFR (CI) | p95 katalog 0,93 ms | p95 checkout **4,99 ms** (ambang 500 ms), 0 oversell dari 3.000 order, `/readyz` 100% selama beban |
| Review subagent | Tidak dijalankan | **2 review keamanan, 4 temuan perlu perbaikan** |
| Komentar review manusia | 0 | 0 |
| UAT (G8) | "done" tanpa catatan | Diterima PO berdasarkan eksekusi agen (C1–C9, ditanyakan di sesi) |

## Waktu per fase (git/GitHub)

| Fase / tugas | Agen | Gerbang (PR dibuka → merge) |
|---|---|---|
| Spec + plan + ADR + kontrak + test-cases + tasks | 11:17 → 11:25 (±8 m) | G1, review plan, G2 di sesi: masing-masing ≤ 2 m; PR #10: 10 m |
| T1 migrasi, kode error, decoder | Merah 11:33 → hijau 13:15 (**jeda 1 j 42 m**, aktif tidak terukur) | PR #11: 3 m |
| T2 keranjang | 13:19 → 13:24 (±5 m) | PR #12: 5 m |
| T3 checkout + review keamanan + perbaikan | 13:30 → 13:42 (±12 m) | PR #13: 3 m |
| T4 GET order + review keamanan + perbaikan | 13:45 → 13:51 (±6 m) | PR #14: 3 m |
| T5 load test + runbook | 13:54 → 13:57 (±3 m) | PR #15: 12 m |
| UAT (G8) | — | 1 m (di sesi) |

**Pengamatan:** tunggu gerbang turun ±37% dibanding fitur 001 walau fitur lebih berat. Penyebab yang terlihat: semua keputusan gerbang dokumen ditanyakan langsung di sesi (dijawab dalam ≤ 2 menit), dan tidak ada PR bertumpuk.

## Yang ditangkap, dan oleh siapa

| Temuan | Ditangkap oleh | Akibat bila lolos |
|---|---|---|
| Replay idempotency tidak identik (`jsonb` menyusun ulang key) — **cacat desain plan** | Test TC-002-18 | Klien yang mengulang checkout menerima body berbeda |
| Data stok salah di test TC-002-21 | Test itu sendiri gagal | — (kesalahan test) |
| **Deadlock** dua checkout bersamaan, keranjang sama, key berbeda (FK `KEY SHARE` vs `FOR UPDATE`) | **Review subagent `security`** | Klik ganda menghasilkan 503/500 |
| **500 bukan 503** saat menunggu kunci (`statement_timeout` 1 s < `lock_timeout` 2 s); mitigasi threat model hanya di kertas | **Review subagent `security`** | Produk laris memberi 500 dan log ERROR |
| `dbtest` tidak memakai `statement_timeout` produksi (temuan di atas tak terlihat di test) | Agen saat mereproduksi temuan review | Kelas bug timeout tidak pernah teruji |
| Data pribadi tanpa `Cache-Control: no-store` | **Review subagent `security`** | Data pelanggan di cache browser/proxy |
| **Test pemindai log bisa lolos tanpa menjalankan GET sukses** | **Review subagent `security`** | Klaim "test menjaga data pribadi" tanpa bukti |
| Karakter Unicode tak terlihat (bidi override) di nama/alamat; redaksi `CheckoutInput` | Review (saran, diterapkan) | Label pengiriman menipu; kebocoran bila input dicatat |
| 6 temuan lint (kompleksitas, De Morgan) | G3 | — |
| Celah spec: checkout keranjang kosong tidak didefinisikan | Agen saat implementasi | Perilaku tak terdefinisi |

**Kesimpulan terpenting pilot:** test-first, uji konkurensi, contract test, dan review oleh penulis **tidak cukup** untuk tingkat Besar. Review subagent dengan konteks bersih menemukan 4 masalah nyata, termasuk satu test yang lemah, yang semuanya lolos dari lapisan lain (F17).

## Definition of Done fitur 002

| Butir DoD (standar 10) | Status |
|---|---|
| Semua tugas selesai dan tertaut ke PR | ✓ T1–T5 → PR #11–#15 |
| Setiap AC punya TC disetujui QA dengan bukti sesuai kelas | ✓ 15 AC → 31 TC otomatis, lulus |
| Kontrak API sesuai `contracts/` | ✓ contract test checkout, keranjang, order + validasi semua kontrak |
| Lolos G3–G6, G8 | Sebagian: G3–G5 ✓, G5 profil Penuh ✓ (2 review keamanan); G6 hanya merge PO tanpa komentar; G8 diterima berdasarkan eksekusi agen |
| Matriks ketertelusuran | Sebagian: BR → REQ → AC → TC → test lengkap; `trace.md` terpisah tidak dibuat |
| Anggaran sumber daya | ✓ load test CI, memori, readiness, invarian stok |
| Spec, plan, ADR, runbook diperbarui | ✓ termasuk 4 penyimpangan dari dokumen yang disetujui (tercatat di PR #13) |
| Monitoring & alert | Sebagian: metrik `checkout_result_total`; alert belum (tanpa lingkungan nyata) |
| Release notes; versi | ✗ belum ada rilis/tag |

## Friksi baru dari fitur 002 (lanjutan F1–F15)

| # | Ringkas | Usulan |
|---|---|---|
| F13 (terulang 3×) | Keputusan yang diminta di PR tidak pernah dijawab (checkbox maupun tabel); keputusan yang ditanyakan di sesi selalu dijawab | Gerbang dan keputusan ditanyakan di kanal interaktif; PR hanya mencatat jawabannya |
| F16 | Lingkungan test tidak memakai parameter sesi produksi | Konfigurasi runtime test integrasi wajib sama dengan produksi |
| F17 | Review subagent menemukan 4 masalah yang lolos dari semua lapisan lain | Review subagent wajib untuk tingkat Besar walau profil Minimal |
| F18 | Agen menulis ke GitHub dengan identitas PO | Identitas bot untuk agen lokal juga |
| F19 | Log waktu tulisan agen salah di 5 baris | Metrik waktu otomatis dari git/PR |

Total friksi kumulatif: **19** (F1–F19) untuk revisi standar.

## Keterbatasan (jujur)

1. Token/biaya tidak terukur; `/cost` tidak dicatat.
2. **Tidak ada review manusia substantif di 15 PR proyek ini**; G6 praktis merge PO. Semua temuan review berasal dari subagent.
3. UAT kedua fitur tanpa eksekusi manusia.
4. Jeda 1 j 42 m di T1 membuat waktu kerja aktif T1 tidak terukur.
5. Agen review CI (4.1) tetap nonaktif; kalibrasi akurasi (temuan salah < 30%) belum bisa diukur. Sebagai pembanding kasar: 2 review subagent menghasilkan 4 temuan perlu perbaikan, 0 terbukti salah (semua direproduksi dengan test merah).
6. Eval lapis 2–3 (9.1) belum dijalankan.

## Status rollout tahap 1 (9.1)

| Syarat keluar tahap 1 | Status |
|---|---|
| Dry-run 1 fitur Sedang | ✓ fitur 001 |
| Dry-run 1 fitur Besar | ✓ fitur 002 |
| Lapis 1–3 lulus | Lapis 1: 19 friksi teridentifikasi; lapis 2–3 belum |
| Waktu pengisian template dinilai wajar | Agen ✓ (dokumen Besar ±8 m); penilaian PO belum diminta |
| Temuan salah agen review < 30% | Proxy subagent: 0/4 salah; agen CI belum aktif |

**Rekomendasi:** keputusan 9.1 = **revisi** (bukan lanjut ke tahap 2 dulu): terapkan 19 friksi sebagai standar v1.16 di atas v1.15 yang sudah terbit, lalu jalankan eval lapis 2–3 dan aktifkan agen review CI sebelum tahap 2.
