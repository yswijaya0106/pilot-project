# Test cases 002 — Keranjang & checkout
Disetujui QA (profil Minimal: PO): PO, 2026-12-04 11:25 WIB (G2, dijawab langsung di sesi) · Sinkron ke: tidak ada

Disusun dari spec 002 (15 AC) dengan partisi ekuivalen, nilai batas, decision table (idempotency), state transition (keranjang, order), dan error guessing (konkurensi, IDOR, kebocoran data pribadi). Data pelanggan sintetis: `Budi Uji`, `budi.uji@example.test`, `+6281200000001`, `Jl. Contoh No. 1, Jakarta`.

| TC | AC | Judul | Jenis | Prioritas | Prasyarat & data | Langkah | Hasil diharapkan | Eksekusi | Alasan kelas | Status |
|----|----|-------|-------|-----------|------------------|---------|------------------|----------|--------------|--------|
| TC-002-1 | AC-002-1 | Buat keranjang | Positif | Tinggi | — | `POST /v1/carts` | 201; `id` UUID; `token` 43 karakter base64url; `status` OPEN; `items` kosong | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-2 | AC-002-1 | Token unik dan hanya hash yang disimpan | Positif | Tinggi | — | Buat 100 keranjang; baca `carts.token_hash` | 100 token berbeda; kolom DB berisi SHA-256 token, bukan token | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-3 | AC-002-2 | Akses keranjang tanpa token, token salah, token keranjang lain | Negatif | Tinggi | Keranjang A dan B | `GET /v1/carts/{A}` tanpa header, dengan token acak, dengan token B | Ketiganya 404 `CART_NOT_FOUND` dengan body identik | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-4 | AC-002-2 | Format header Authorization salah | Negatif | Sedang | Keranjang A | `Basic xxx`, `Bearer` kosong, token 1 MB | 404 `CART_NOT_FOUND`; tidak ada 500 | Auto-Unit | Parsing murni | dieksekusi-lulus |
| TC-002-5 | AC-002-3 | Atur kuantitas, idempoten, hapus | State | Tinggi | Produk aktif P1 | PUT qty 3; PUT qty 3 lagi; PUT qty 0 | 200 qty 3; 200 qty 3 (sama); 200 item hilang | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-6 | AC-002-4 | Kuantitas di luar batas | Batas | Tinggi | — | qty -1, 11, 1.5, "3", tanpa field, field tambahan | 400 `VALIDATION_ERROR` dengan `fields`; keranjang tidak berubah | Auto-Unit | Validasi murni | dieksekusi-lulus |
| TC-002-7 | AC-002-4 | Kuantitas di batas | Batas | Sedang | Produk aktif | qty 1 dan 10 | 200 | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-8 | AC-002-4 | Produk tidak ada / nonaktif | Negatif | Tinggi | Produk nonaktif P9 | PUT untuk UUID acak dan P9 | 404 `PRODUCT_NOT_FOUND`; keranjang tidak berubah | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-9 | AC-002-4 | Produk ke-21 | Batas | Tinggi | 21 produk aktif | Tambah 20 produk, lalu ke-21; ubah kuantitas produk ke-5 | Ke-21: 409 `CART_LIMIT_EXCEEDED`; ubah produk yang sudah ada tetap 200 | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-10 | AC-002-5 | Total mengikuti harga saat ini | Positif | Tinggi | A = 150.000, B = 20.000 | 2 × A, 1 × B; GET; ubah harga A ke 160.000; GET | Total 320.000 lalu 340.000; `unit_price` dan `subtotal` per item benar | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-11 | AC-002-6 | Checkout berhasil | Positif | Tinggi | Stok A 5/0, B 5/0; keranjang 2 × A, 1 × B | Checkout dengan data valid dan key baru | 201 `PENDING_PAYMENT`; total 320.000; `expires_at` = waktu DB + 15 menit (toleransi 5 s); `reserved` A = 2, B = 1; respons tanpa data pelanggan | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-12 | AC-002-6 | Harga snapshot | State | Tinggi | Setelah TC-002-11 | Ubah harga A; GET order | `unit_price` A tetap 150.000, total tetap 320.000 | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-13 | AC-002-6 | Keranjang terkunci setelah checkout | State | Tinggi | Setelah TC-002-11 | PUT item | 409 `CART_CHECKED_OUT` | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-14 | AC-002-7 | Stok kurang membatalkan semua | Negatif | Tinggi | A tersedia 5, B tersedia 1; keranjang 2 × A, 2 × B | Checkout | 409 `OUT_OF_STOCK`, `shortages` = [B: requested 2, available 1]; `reserved` A dan B tidak berubah; tidak ada order; keranjang masih OPEN | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-15 | AC-002-7 | Produk dinonaktifkan setelah masuk keranjang | Negatif | Sedang | A di keranjang lalu dinonaktifkan | Checkout | 409 `OUT_OF_STOCK`, A available 0 | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-16 | AC-002-8 | 50 checkout bersamaan, stok 10 | Non-fungsional | Tinggi | Produk C stok 10; 50 keranjang berisi 1 × C | 50 goroutine checkout serentak | Tepat 10 × 201, 40 × 409 `OUT_OF_STOCK`; `reserved` C = 10; 0 × 5xx | Auto-API | Konkurensi nyata butuh DB | dieksekusi-lulus |
| TC-002-17 | AC-002-8 | Produk beririsan tanpa deadlock | Non-fungsional | Tinggi | Produk D, E stok besar; 20 keranjang D+E, 20 keranjang E+D (urutan tambah terbalik) | 40 checkout serentak | 40 × 201; tidak ada error deadlock atau 503 | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-18 | AC-002-9 | Replay dengan key dan isi sama | Positif | Tinggi | Setelah TC-002-11 | Checkout ulang key yang sama, isi sama | 201 dengan body identik (order sama); `reserved` tidak bertambah | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-19 | AC-002-9 | Key sama, isi berbeda | Negatif | Tinggi | Setelah TC-002-11 | Checkout key sama, alamat berbeda | 422 `IDEMPOTENCY_KEY_REUSED` | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-20 | AC-002-9 | Format idempotency key | Batas | Tinggi | — | Tanpa header; 7 karakter; 65 karakter; karakter `!`; 8 dan 64 karakter valid | 4 pertama: 400 `VALIDATION_ERROR`; 8 dan 64: lolos validasi | Auto-Unit | Validasi murni | dieksekusi-lulus |
| TC-002-21 | AC-002-10 | Key sama bersamaan | Non-fungsional | Tinggi | Keranjang siap checkout | 2 checkout serentak dengan key sama | Tepat 1 order di DB; keduanya menerima order yang sama, atau satu 409 `REQUEST_IN_PROGRESS` yang berhasil saat diulang | Auto-API | Konkurensi nyata | dieksekusi-lulus |
| TC-002-22 | AC-002-11 | Validasi data pelanggan | Negatif | Tinggi | — | Email tanpa @; telepon `+1555…`, `08123`, 14 digit; nama kosong; nama 101 karakter; alamat 9 dan 501 karakter | 400 `VALIDATION_ERROR`; `fields` menyebut field yang salah; pesan tidak memuat nilai input | Auto-Unit | Validasi murni | dieksekusi-lulus |
| TC-002-23 | AC-002-11 | Data pelanggan di batas | Batas | Sedang | — | Telepon `0` + 8 digit (`081234567`, total 9) dan `+62` + 12 digit; nama 100 karakter; alamat 10 dan 500 karakter. Pembanding ditolak: `0` + 7 digit dan `+62` + 13 digit | Batas atas/bawah lolos; pembanding ditolak | Auto-Unit | Validasi murni | dieksekusi-lulus |
| TC-002-24 | AC-002-12 | Data pribadi tidak di log | Non-fungsional | Tinggi | Logger ke buffer | Jalankan alur buat → isi → checkout (sukses, stok kurang, validasi gagal) → GET order | Buffer log tidak memuat nama, email, telepon, alamat sintetis, maupun token keranjang | Auto-API | Butuh alur penuh | dieksekusi-lulus |
| TC-002-25 | AC-002-13 | Riwayat status saat order dibuat | State | Tinggi | Setelah TC-002-11 | Baca `order_status_history` | Tepat 1 baris: `NULL → PENDING_PAYMENT`, reason `checkout` | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-26 | AC-002-13 | Riwayat append-only | Negatif | Tinggi | Setelah TC-002-25 | `UPDATE` dan `DELETE` baris riwayat | Keduanya ditolak trigger | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-27 | AC-002-14 | GET order dengan token yang benar | Positif | Tinggi | Setelah TC-002-11 | `GET /v1/orders/{id}` dengan token keranjang | 200; status, item snapshot, total, `expires_at`, data pelanggan | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-28 | AC-002-14 | GET order tanpa / dengan token lain | Negatif | Tinggi | Order O1 milik keranjang A, keranjang B | Tanpa token; token B; UUID order acak | Ketiganya 404 `ORDER_NOT_FOUND` dengan body identik | Auto-API | Butuh DB | dieksekusi-lulus |
| TC-002-29 | AC-002-1, -5, -6, -7, -14 | Respons sesuai kontrak | Positif | Tinggi | — | Validasi respons nyata terhadap `cart-order.yaml` | Semua respons valid | Auto-API | Contract test | dieksekusi-lulus |
| TC-002-30 | AC-002-15 | Beban checkout | Non-fungsional | Tinggi | 1.000 produk stok besar | k6: 50 checkout/detik × 60 s (buat keranjang, isi 1–3 produk, checkout) | p95 checkout < 500 ms; 0 × 5xx; 0 iterasi terbuang | Auto-API | Skrip k6 terjadwal/manual | dieksekusi-lulus |
| TC-002-31 | — (keamanan) | Body terlalu besar | Negatif | Sedang | — | Checkout dengan body 17 KB | 400 `VALIDATION_ERROR` atau 413; tidak ada 500 | Auto-Unit | Middleware | dieksekusi-lulus |

Catatan TC-002-23: AC-002-11 "9–13 digit" dihitung termasuk angka `0` di depan, setara dengan pola kontrak `^(\+62|0)[0-9]{8,12}$` (8–12 digit setelah prefiks).

Jenis: Positif | Negatif | Batas | State | Non-fungsional | Regresi | UX
Eksekusi: Auto-Unit | Auto-API | Auto-E2E | Manual | Kandidat-Auto
Status: draft | disetujui | otomatis | dieksekusi-lulus | dieksekusi-gagal

## Ringkasan
- 31 TC: Auto-Unit 6, Auto-API 25, Manual 0. Tidak ada Auto-E2E UI (backend saja); alur end-to-end diuji sebagai test API Go (keputusan PO: tanpa Katalon).
- Setiap AC punya ≥ 1 TC; AC dengan input/aturan punya TC negatif; 3 TC konkurensi nyata (TC-002-16, -17, -21).
