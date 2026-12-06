# Paket kickoff — pilot-order (standar 11.0)

Dihasilkan agen dari jawaban PO pada 2026-12-04. Semua angka NFR dan anggaran adalah **usulan default, perlu konfirmasi**. Data dan pengguna sintetis; repo publik.

## A. Pemahaman & asumsi

Layanan backend pemesanan untuk toko daring kecil: pelanggan melihat katalog, checkout dengan stok terjamin, membayar lewat penyedia pembayaran (disimulasikan), dan keluhan pelanggan diklasifikasikan otomatis untuk antrean CS. Tujuan utama proyek bukan bisnis, melainkan **mengukur penerapan standar v1.14** (rollout tahap 1, 9.1).

| # | Asumsi | Status |
|---|---|---|
| S1 | Satu developer + agen; PO = pemilik repo | Dikonfirmasi |
| S2 | Backend API saja (tanpa UI); klien diuji lewat HTTP | Dikonfirmasi |
| S3 | Penyedia pembayaran disimulasikan oleh modul `fakepay` dengan webhook bertanda tangan HMAC | Perlu konfirmasi |
| S4 | Mata uang tunggal IDR; harga bilangan bulat rupiah | Perlu konfirmasi |
| S5 | Skala: 1.000 produk, 50.000 order/bulan, puncak 200 request/detik | Perlu konfirmasi |
| S6 | Belum ada lingkungan staging/produksi; "deploy" = container lokal + CI | Perlu konfirmasi |

## B. Klasifikasi

- **Profil tim:** Minimal (12.14). Aturan profil 2 berlaku: pembayaran, data pribadi, dan kontrak API publik memakai G5 dan review profil Penuh.
- **Jenis solusi:** monolit modular (ADR 0001).
- **Tingkat per fitur:** lihat F.

## C. Usulan solusi

```
            HTTP (JSON)
 klien ───────────────▶ cmd/api ── middleware: trace, access log, recover, timeout
                           │
     ┌──────────┬──────────┼───────────┬─────────────┬──────────────┐
  catalog     cart       order       payment      complaint      platform
  (produk,   (keranjang) (checkout,  (fakepay,    (klasifikasi   (config, logging,
   stok)                  status)     webhook)     LLM, 1.4)      db pool, apperr)
     └──────────┴──────────┴───────────┴─────────────┴──────────────┘
                           │  satu transaksi lokal + tabel outbox
                      PostgreSQL 17
```

| Keputusan | Rekomendasi | Alternatif dan alasan ditolak |
|---|---|---|
| Arsitektur | Monolit modular (ADR 0001) | Microservice: tanpa kebutuhan skala/tim |
| HTTP | `net/http` standard library | Gin/Echo: dependency tambahan tanpa manfaat nyata |
| DB | PostgreSQL + pgx v5, SQL eksplisit | ORM: sulit di-`EXPLAIN`, risiko N+1 tersembunyi |
| Event | Tabel outbox + worker dalam proses | Broker (Kafka/RabbitMQ): belum dibutuhkan |
| Fitur AI | Panggilan LLM dengan output terstruktur, di balik interface; eval di CI. Penyedia: DeepSeek (Q2, dijawab 2026-12-06; rekomendasi awal Claude API) | Model lokal: kualitas dan biaya operasional belum sebanding untuk pilot |

**Anggaran sumber daya awal (1.2, baseline awal):** p95 baca ≤ 200 ms, checkout ≤ 500 ms; memori ≤ 128 MB; pool DB ≤ 10; startup ≤ 5 s (constitution 4, 10).

**Risiko & ancaman utama:** oversell stok saat checkout bersamaan; pembayaran ganda/duplikat webhook; webhook palsu; data pribadi pelanggan di log dan di prompt LLM; prompt injection lewat teks keluhan.

## D. Strategi implementasi

1. **Walking skeleton** (di fitur 001): `cmd/api`, config, logging (1.3), pool DB, migrasi, health/readiness, access log, CI hijau.
2. **Kontrak dulu:** OpenAPI per fitur di `specs/NNN/contracts/`.
3. **Fitur MVP** berurutan; risiko tertinggi (002–003) langsung setelah 001 karena 001 menyiapkan model data stok.
4. Rilis: tidak ada produksi; setiap fitur selesai = PR merged + CI hijau + catatan pengukuran.

## E. Checklist

- Fase 0 (11.1): PR #1.
- Definition of Ready fitur 001: spec disetujui PO, tanpa `[NEEDS CLARIFICATION]` blocking, setiap AC bisa diturunkan jadi test case.
- Gerbang per fitur: Sedang → G1, G3–G6; Besar → G1–G6 + G5 profil Penuh (tanpa G7/G8 produksi; UAT ringan oleh PO lewat skenario HTTP).
- Test: unit + integration dengan PostgreSQL nyata di CI; contract test terhadap OpenAPI; load test sederhana untuk NFR latency di fitur 002.

## F. Ketertelusuran awal

| BR | Kebutuhan bisnis | Fitur | Tingkat |
|---|---|---|---|
| BR-1 | Pelanggan melihat katalog dan stok tersedia | 001 Katalog & stok | Sedang |
| BR-2 | Checkout dengan stok terjamin (tanpa oversell) | 002 Keranjang & checkout | Besar |
| BR-3 | Pembayaran lewat penyedia; status order mengikuti hasil pembayaran | 003 Pembayaran | Besar |
| BR-4 | Order tidak dibayar dalam 15 menit dibatalkan dan stok dikembalikan | 003 Pembayaran | Besar |
| BR-5 | Admin mengelola produk dan stok | 005 Admin katalog (auth) | Besar |
| BR-6 | Keluhan pelanggan diklasifikasikan otomatis untuk antrean CS | 004 Klasifikasi keluhan (LLM) | Besar |
| BR-7 | Perubahan status order dan pembayaran bisa diaudit | 002, 003 | Besar |

## G. Pertanyaan tersisa (non-blocking)

| # | Pertanyaan | Default yang dipakai | Penjawab | Tenggat |
|---|---|---|---|---|
| Q1 | Konfirmasi asumsi S3–S6 | Seperti tabel A | PO | Sebelum G1 fitur 001 |
| Q2 | Penyedia LLM untuk fitur 004 dan kebijakan data | **Dijawab 2026-12-06 (PO, di sesi): DeepSeek**, teks keluhan disamarkan sebelum dikirim (default awal: Claude API) | PO | Sebelum spec 004 |
| Q3 | Autentikasi admin (BR-5) | Ditunda ke fitur 005; 001 hanya endpoint baca publik | PO | Sebelum spec 005 |

## H. Langkah berikutnya

Keputusan yang diminta dari PO:
1. Review dan merge PR #1 (fondasi).
2. Konfirmasi asumsi S3–S6 atau koreksi.
3. Setujui spec 001 (G1) di PR fitur 001; setelah itu plan 001 direview dan implementasi dimulai.
