# Spec 001 — Katalog & stok

## Tujuan & alasan bisnis
Pelanggan bisa melihat produk yang dijual beserta stok yang benar-benar tersedia, sebagai dasar keranjang dan checkout (fitur 002). Fitur ini juga membangun walking skeleton layanan (D.1 kickoff).
Metrik keberhasilan: katalog bisa dipaginasi tanpa duplikasi/terlewat; p95 ≤ 200 ms pada 200 request/detik.
Sumber: docs/kickoff.md BR-1 · Notulen kickoff 2026-12-04

Tingkat: **Sedang** (satu modul, tanpa data pribadi, kontrak API baru tetapi belum dipakai klien eksternal). Endpoint admin (BR-5) sengaja di luar cakupan karena menyentuh autentikasi (tingkat Besar).

## User story
- Sebagai pelanggan, saya ingin melihat daftar produk aktif dengan harga dan stok tersedia, agar saya tahu apa yang bisa dibeli.
- Sebagai pelanggan, saya ingin membuka detail satu produk, agar saya bisa memutuskan sebelum memasukkannya ke keranjang.
- Sebagai operator, saya ingin tahu apakah layanan hidup dan siap melayani, agar bisa mendeteksi gangguan database.

## Requirement
- REQ-001-1 (BR-1): Daftar produk aktif dipaginasi keyset, urut terbaru dulu (`created_at` turun, lalu `id` turun), `limit` default 20, maksimum 100.
- REQ-001-2 (BR-1): Detail produk aktif berdasarkan ID.
- REQ-001-3 (BR-1): Stok tersedia = `on_hand − reserved`, tidak pernah ditampilkan negatif. Kolom `reserved` disiapkan untuk fitur 002.
- REQ-001-4 (BR-1): Harga dalam rupiah sebagai bilangan bulat dengan kode mata uang `IDR`.
- REQ-001-5 (kickoff C, constitution 4 & 10): Endpoint baca memenuhi p95 ≤ 200 ms pada 200 request/detik dan memakai ≤ 2 query SQL per request, berapa pun ukuran halaman.
- REQ-001-6 (constitution 5, standar 1.3): Setiap request menghasilkan tepat satu access log JSON dengan `trace_id`; tersedia endpoint liveness dan readiness.

## Acceptance criteria
- AC-001-1 (REQ-001-1): Given 25 produk aktif, When `GET /v1/products?limit=10`, Then 200 berisi 10 item terurut `created_at` turun lalu `id` turun, dan `next_cursor` tidak kosong.
- AC-001-2 (REQ-001-1): Given `next_cursor` dari halaman pertama, When halaman berikutnya diminta (walau ada produk baru dibuat di antara dua panggilan), Then item berikutnya muncul tanpa duplikasi dan tanpa ada yang terlewat; halaman terakhir mengembalikan `next_cursor` = `null`.
- AC-001-3 (REQ-001-1): Given `limit` < 1, `limit` > 100, atau `cursor` yang tidak valid, When daftar diminta, Then 400 dengan `error.code` = `VALIDATION_ERROR`. Tanpa `limit`, Then 20 item dikembalikan.
- AC-001-4 (REQ-001-1): Given produk nonaktif, When daftar diminta, Then produk tersebut tidak muncul.
- AC-001-5 (REQ-001-2, REQ-001-4): Given produk aktif, When `GET /v1/products/{id}`, Then 200 berisi `id`, `sku`, `name`, `description`, `price.amount` (bilangan bulat), `price.currency` = `IDR`, `available_stock`.
- AC-001-6 (REQ-001-2): Given ID yang tidak ada atau produk nonaktif, When detail diminta, Then 404 dengan `error.code` = `PRODUCT_NOT_FOUND`; Given ID bukan UUID, Then 400 `VALIDATION_ERROR`.
- AC-001-7 (REQ-001-3): Given `on_hand` = 5 dan `reserved` = 2, Then `available_stock` = 3; Given `reserved` ≥ `on_hand`, Then `available_stock` = 0.
- AC-001-8 (REQ-001-5): Given halaman berukuran 100, When daftar diminta, Then jumlah query SQL yang dijalankan ≤ 2 (diukur dengan penghitung query di test integrasi).
- AC-001-9 (REQ-001-5): Given 1.000 produk dan beban 200 request/detik selama 60 detik di lingkungan CI, Then p95 latency daftar dan detail ≤ 200 ms dan tanpa error 5xx.
- AC-001-10 (REQ-001-6): Given request apa pun, Then tepat satu baris access log JSON ditulis berisi `trace_id`, `http.method`, `http.route` (template, mis. `/v1/products/{id}`), `http.status_code`, `duration_ms`; bila klien mengirim header `traceparent` yang valid, `trace_id` sama dengan nilainya.
- AC-001-11 (REQ-001-6): Given proses berjalan, When `GET /healthz`, Then 200; Given database tidak bisa dihubungi, When `GET /readyz`, Then 503, dan 200 setelah database pulih.

## Data
- Data pribadi yang diproses: tidak ada.
- Data produk sintetis; seed hanya untuk lingkungan dev/test.

## Non-functional requirements
- Latency: p95 ≤ 200 ms (AC-001-9) · Throughput: 200 request/detik per instance · Availability: tidak ditetapkan untuk pilot
- Volume data & pertumbuhan: ±1.000 produk, tumbuh < 10%/bulan · Memori/CPU: sesuai constitution 10 · Offline: tidak berlaku
- Keamanan: endpoint baca publik tanpa autentikasi; input `limit`, `cursor`, dan `id` divalidasi; tanpa SQL dinamis

## Di luar cakupan
- Membuat, mengubah, atau menonaktifkan produk dan stok lewat API (fitur 005, butuh autentikasi)
- Pencarian, kategori, gambar produk, harga promo
- Reservasi stok (fitur 002)

## Pertanyaan terbuka
Tidak ada. Tiga default berikut dikonfirmasi PO saat G1 (2026-12-04):
- [DIKONFIRMASI] Urutan default "terbaru dulu" — default: ya.
- [DIKONFIRMASI] Mata uang hanya IDR, harga bilangan bulat rupiah — default: ya (asumsi S4).
- [DIKONFIRMASI] `limit` maksimum 100 — default: ya.

## Riwayat perubahan
| Tanggal | Perubahan | Dampak (AC/tugas/kontrak) | Disetujui |
|---|---|---|---|
| 2026-12-04 | Draf awal | — | — |
| 2026-12-04 | G1 disetujui PO, termasuk 3 default di "Pertanyaan terbuka" | — | PO, 2026-12-04 09:40 WIB |
