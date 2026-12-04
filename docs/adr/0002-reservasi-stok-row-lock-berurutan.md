# 0002 — Reservasi stok dengan row lock berurutan dalam satu transaksi
Status: Diusulkan · Tanggal: 2026-12-04 · Pemutus: tech lead (PO pada profil Minimal)

## Konteks
Checkout (spec 002) harus memesan stok semua item keranjang secara atomik tanpa oversell, termasuk saat 50 checkout bersamaan memperebutkan stok 10 (AC-002-8), dan target p95 ≤ 500 ms (REQ-002-9). Keranjang bisa berisi sampai 20 produk; dua keranjang dengan produk yang beririsan bisa checkout bersamaan. Requirement: REQ-002-4, REQ-002-6.

## Keputusan
Dalam satu transaksi: kunci baris `stock` semua produk keranjang dengan `SELECT … FOR UPDATE` **berurutan menurut `product_id`**, periksa stok tersedia di aplikasi, lalu satu `UPDATE` untuk semua item. Urutan kunci yang deterministik mencegah deadlock antar-checkout dengan produk beririsan.

## Alternatif yang ditolak
- `UPDATE … WHERE on_hand - reserved >= qty` per item tanpa kunci eksplisit — urutan kunci antar-item tidak deterministik (risiko deadlock untuk keranjang multi-produk) dan kegagalan di item ke-n butuh rollback sebagian yang sama saja.
- Optimistic locking (kolom versi + retry) — pada kontensi tinggi (AC-002-8) retry berulang menaikkan latency dan beban; logika retry menambah kompleksitas.
- Advisory lock per produk — menduplikasi fungsi row lock dan lebih mudah salah dilepas.
- Antrean/worker reservasi — konsisten akhir (eventual), membuat checkout asinkron; belum dibutuhkan pada 50 checkout/detik (YAGNI).

## Konsekuensi
- Positif: tanpa oversell oleh desain; tanpa deadlock untuk produk beririsan; satu transaksi pendek tanpa panggilan eksternal (standar 1.2).
- Negatif/utang: checkout pada produk yang sama diserialisasi; produk sangat laris menjadi titik antre. Diterima untuk skala pilot (asumsi S5).
- Yang harus dipantau: p95 checkout dan waktu tunggu lock (`pg_stat_activity` wait_event `Lock`); dinilai ulang bila p95 > 500 ms di load test.
