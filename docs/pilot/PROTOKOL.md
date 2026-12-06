# Protokol pengukuran pilot

Pilot ini menjalankan **rollout tahap 1** standar (9.1): satu proyek, dry-run satu fitur Sedang dan satu fitur Besar,
dengan pencatatan waktu, gerbang, dan friksi. Hasilnya menjadi masukan untuk log evaluasi standar (12.20).

## Yang diukur

| Metrik | Cara | Sumber standar |
|---|---|---|
| Waktu pengisian template per artefak (spec, plan, tasks, test-cases) | Jam mulai/selesai di LOG.md | 9 Beban template, 9.1 tahap 1 |
| Waktu tunggu gerbang (G1, G2, approval PR) | Jam PR/komentar persetujuan | 9 Bottleneck gerbang |
| Jumlah putaran revisi per artefak | Jumlah commit revisi setelah review | 9 Kualitas spec |
| Rework PR agen | Temuan [BLOCKER]/[PERLU PERBAIKAN] dari reviewer manusia per PR | 9 Rework PR agen |
| Akurasi agen review | Temuan dinilai valid/salah oleh manusia (kalibrasi 2 minggu) | 4.1 |
| Token & biaya per tugas yang diterima | `/cost` di Claude Code atau admin console, dicatat per tugas | 9.1 |
| Integritas test | Test dihapus/di-skip/dilonggarkan (harus 0) | 7.2 |
| Mode kerja | Tanpa agen / interaktif / latar belakang per tugas, dan hasilnya | 4.5 |
| Friksi standar | Aturan yang ambigu, bertentangan, atau terlalu berat | 9.1 lapis 1 |

## Rencana fitur (dari docs/kickoff.md)

| Fitur | Tingkat | Bagian standar yang diuji |
|---|---|---|
| 001 Katalog & stok | Sedang | Alur Sedang, 1.1, 1.2 (DB, paginasi), 1.3, test-first |
| 002 Keranjang & checkout | Besar | LLD, threat model, transaksi + reservasi stok, idempotensi |
| 003 Pembayaran (webhook simulasi) | Besar | Verifikasi tanda tangan, outbox, G5 profil Penuh |
| 004 Klasifikasi keluhan pelanggan (LLM) | Besar | 1.4 A1–A10, eval di CI |
| Perubahan Kecil (beberapa) | Kecil | Mode latar belakang 4.5 |

## Aturan pencatatan
- Setiap langkah selesai → satu baris di LOG.md (waktu WIB, pelaksana, model, hasil, friksi).
- Angka token/biaya hanya dicatat dari sumber terukur; bila tidak tersedia, tulis "tidak terukur", jangan diperkirakan.
- Keputusan pilot: lanjut / revisi / rombak sesuai kriteria 9.1.

## Versi standar yang diukur
- Fitur 001 dan 002: v1.14 (salinan di repo saat itu).
- Mulai fitur 003: v1.17 (memuat 19 friksi dari fitur 001–002; 12.20). Perbandingan 002 → 003 menunjukkan efek revisi.
- Setelah fitur 003: v1.18 (F20 bukti uji mutasi dan cabang balapan; F21 secret uji berentropi rendah dan secret scan lokal). Fitur berikutnya diukur terhadap v1.18.
- Fitur 004: v1.20.1. v1.19 (disusun sesi lain atas persetujuan pengguna; memperkuat 1.4 Fitur AI: eval retrieval vs jawaban dan LLM-as-judge terkalibrasi (A2), parameter generasi & few-shot di-pin (A3), moderasi (A4), verifikasi kutipan (A5), eval ulang trafik produksi (A7), A11 RAG, A12 urutan prompt → few-shot → RAG → fine-tune). Ditambah v1.20: bagian baru 1.5 Database & SQL (D1–D10: query berparameter, integritas skema, index, agregasi di DB, data besar & laporan, batch, konkurensi/isolation, partisi, observasi query, test volume realistis). Ditambah v1.20.1 (editorial: inti ≤ 180 baris; riwayat versi dan tabel temuan pilot 12.20 dipindah ke `docs/STANDAR-CHANGELOG.md`; 1.4 dan 1.5 berlabel baseline). Temuan pilot berikutnya dicatat di tabel log `docs/STANDAR-CHANGELOG.md`. Semuanya disalin ke repo atas persetujuan PO yang ditanyakan langsung di sesi ini.
