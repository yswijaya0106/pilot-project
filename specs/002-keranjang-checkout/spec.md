# Spec 002 — Keranjang & checkout

## Tujuan & alasan bisnis
Pelanggan bisa menyusun keranjang dan checkout dengan **stok yang dijamin**: dua pelanggan tidak pernah membeli unit stok terakhir yang sama (tanpa oversell), dan checkout yang diulang karena jaringan putus tidak membuat order ganda. Order yang dibuat menunggu pembayaran (fitur 003).
Metrik keberhasilan: 0 oversell pada uji konkurensi; 0 order ganda untuk idempotency key yang sama; p95 checkout ≤ 500 ms (constitution 4).
Sumber: docs/kickoff.md BR-2, BR-7 · constitution 11 (idempotency key)

Tingkat: **Besar** — transaksi lintas modul (cart, order, stok katalog), data pribadi pelanggan (nama, email, telepon, alamat), kontrak API baru. G5 dan review memakai profil Penuh (CLAUDE.md, aturan profil 2).

## User story
- Sebagai pelanggan tamu, saya ingin membuat keranjang dan mengubah isinya tanpa membuat akun, agar bisa langsung berbelanja.
- Sebagai pelanggan, saya ingin checkout dan langsung tahu apakah stoknya tersedia, agar tidak membayar barang yang ternyata habis.
- Sebagai pelanggan dengan koneksi tidak stabil, saya ingin checkout yang saya ulang tidak membuat order kedua.
- Sebagai tim CS, saya ingin setiap perubahan status order tercatat, agar keluhan bisa ditelusuri.

## Requirement
- REQ-002-1 (BR-2): Keranjang tamu dibuat tanpa akun. Akses keranjang memakai **token keranjang** rahasia yang hanya dikembalikan sekali saat pembuatan; server hanya menyimpan hash-nya.
- REQ-002-2 (BR-2): Isi keranjang diatur per produk dengan kuantitas 1..10; kuantitas 0 menghapus item; maksimal 20 produk berbeda per keranjang; hanya produk aktif yang bisa ditambahkan.
- REQ-002-3 (BR-2): Melihat keranjang menampilkan item, harga satuan **saat ini**, subtotal per item, dan total.
- REQ-002-4 (BR-2): Checkout memesan (reserve) stok seluruh item secara **atomik**: semua item berhasil dipesan atau tidak ada sama sekali. Stok tersedia (`on_hand − reserved`) tidak pernah negatif.
- REQ-002-5 (BR-2): Checkout membuat order berstatus `PENDING_PAYMENT` dengan harga **disalin saat checkout** (snapshot), total, dan batas waktu pembayaran 15 menit (`expires_at`; pelepasan stok saat kedaluwarsa dikerjakan di fitur 003, BR-4).
- REQ-002-6 (constitution 11): Checkout wajib membawa header `Idempotency-Key`. Permintaan ulang dengan key dan isi yang sama mengembalikan order yang sama tanpa memesan stok lagi; key yang sama dengan isi berbeda ditolak.
- REQ-002-7 (BR-2, UU PDP): Checkout mengumpulkan data pelanggan minimal untuk pengiriman: nama, email, telepon, alamat. Data ini tidak pernah masuk log, tidak ditampilkan ke selain pemegang token, dan punya retensi tertulis.
- REQ-002-8 (BR-7): Setiap perubahan status order (termasuk pembuatan) dicatat di riwayat status yang tidak diubah (append-only), dengan waktu dan alasan.
- REQ-002-9 (constitution 4): Checkout memenuhi p95 ≤ 500 ms pada 50 checkout/detik.

## Acceptance criteria
- AC-002-1 (REQ-002-1): Given tidak ada keranjang, When `POST /v1/carts`, Then 201 berisi `id` dan `token` (≥ 32 byte acak, base64url); token yang sama tidak pernah dikembalikan lagi oleh endpoint mana pun.
- AC-002-2 (REQ-002-1): Given keranjang milik token A, When diakses tanpa token, dengan token salah, atau dengan token keranjang lain, Then 404 `CART_NOT_FOUND` (tidak membedakan "tidak ada" dan "bukan milik Anda").
- AC-002-3 (REQ-002-2): Given keranjang kosong, When `PUT /v1/carts/{id}/items/{product_id}` dengan `quantity` 3 untuk produk aktif, Then 200 dan keranjang berisi produk itu dengan kuantitas 3; diulang dengan `quantity` 3 → hasil sama (idempoten); `quantity` 0 → item terhapus.
- AC-002-4 (REQ-002-2): Given `quantity` < 0, > 10, atau bukan bilangan bulat, atau produk nonaktif/tidak ada, atau produk ke-21, Then 400 `VALIDATION_ERROR` atau 404 `PRODUCT_NOT_FOUND` (produk), atau 409 `CART_LIMIT_EXCEEDED` (produk ke-21); keranjang tidak berubah.
- AC-002-5 (REQ-002-3): Given keranjang berisi 2 × produk A (harga 150.000) dan 1 × produk B (20.000), When `GET /v1/carts/{id}`, Then `total.amount` = 320.000, setiap item punya `unit_price` dan `subtotal`; bila harga A berubah, total mengikuti harga baru (belum snapshot).
- AC-002-6 (REQ-002-4, REQ-002-5): Given stok tersedia mencukupi, When checkout dengan data pelanggan valid dan `Idempotency-Key` baru, Then 201 berisi order `PENDING_PAYMENT`, item dengan harga snapshot, total, dan `expires_at` = waktu checkout + 15 menit; `reserved` setiap produk bertambah sebesar kuantitasnya; keranjang ditandai `CHECKED_OUT` dan tidak bisa diubah lagi (409 `CART_CHECKED_OUT`).
- AC-002-7 (REQ-002-4): Given salah satu item stoknya kurang, When checkout, Then 409 `OUT_OF_STOCK` berisi daftar `product_id` yang kurang beserta stok tersedianya; **tidak ada** `reserved` yang berubah untuk item mana pun, tidak ada order dibuat, keranjang tetap bisa diubah.
- AC-002-8 (REQ-002-4): Given produk dengan stok tersedia 10, When 50 checkout bersamaan dari 50 keranjang masing-masing berisi 1 unit produk itu, Then tepat 10 checkout berhasil (201) dan 40 mendapat 409 `OUT_OF_STOCK`; `reserved` akhir = 10; tidak ada 5xx.
- AC-002-9 (REQ-002-6): Given checkout berhasil dengan key K, When checkout diulang dengan key K dan isi yang sama (termasuk setelah keranjang `CHECKED_OUT`), Then respons identik (201, order yang sama) dan `reserved` tidak bertambah; Given key K dengan isi berbeda, Then 422 `IDEMPOTENCY_KEY_REUSED`; Given tanpa header atau key bukan 8..64 karakter `[A-Za-z0-9_-]`, Then 400 `VALIDATION_ERROR`.
- AC-002-10 (REQ-002-6): Given dua checkout bersamaan dengan key K yang sama untuk keranjang yang sama, Then tepat satu order dibuat dan keduanya menerima order yang sama (atau salah satunya 409 `REQUEST_IN_PROGRESS` dan berhasil saat diulang).
- AC-002-11 (REQ-002-7): Given data pelanggan dengan email tidak valid, telepon bukan format Indonesia (`+62` atau `0`, 9–13 digit), nama/alamat kosong atau melebihi batas, Then 400 `VALIDATION_ERROR` dengan daftar field yang salah, tanpa menyebut nilainya.
- AC-002-12 (REQ-002-7): Given checkout dengan data pelanggan, Then tidak ada nama, email, telepon, atau alamat di log aplikasi mana pun (diverifikasi test yang memindai keluaran log), dan respons `GET /v1/orders/{id}` hanya menampilkannya kepada pemegang token keranjang terkait.
- AC-002-13 (REQ-002-8): Given order baru, Then riwayat status berisi satu baris `NULL → PENDING_PAYMENT` dengan alasan `checkout`; baris riwayat tidak bisa di-UPDATE atau DELETE oleh role aplikasi.
- AC-002-14 (REQ-002-5): Given order berhasil, When `GET /v1/orders/{id}` dengan token keranjang terkait, Then 200 berisi status, item snapshot, total, dan `expires_at`; token lain atau tanpa token → 404 `ORDER_NOT_FOUND`.
- AC-002-15 (REQ-002-9): Given 1.000 produk dan beban 50 checkout/detik selama 60 detik di CI (stok cukup), Then p95 checkout ≤ 500 ms dan tanpa 5xx.

## Data
- Data pribadi yang diproses: nama, email, telepon, alamat pengiriman pelanggan tamu.
- Dasar pemrosesan: pelaksanaan pesanan (kontrak) — hanya untuk pengiriman dan layanan pelanggan.
- Retensi (dikonfirmasi G1): **2 tahun sejak order selesai**, lalu dianonimkan; keranjang yang tidak di-checkout dihapus setelah 30 hari.
- Data seluruhnya sintetis di repo publik ini.

## Non-functional requirements
- Latency: checkout p95 ≤ 500 ms; keranjang p95 ≤ 200 ms · Throughput: 50 checkout/detik per instance
- Keamanan: token keranjang 256-bit, disimpan sebagai hash SHA-256, dibandingkan waktu-konstan; data pribadi tidak di log (L7); query berparameter; batas ukuran body 16 KB
- Konsistensi: reservasi stok dan pembuatan order dalam satu transaksi; tanpa oversell (AC-002-8)
- Volume: ±50.000 order/bulan (asumsi S5), riwayat status ±3 baris per order

## Di luar cakupan
- Pembayaran, webhook, pelepasan stok saat kedaluwarsa (fitur 003)
- Akun pelanggan dan login; menggabungkan keranjang
- Ongkos kirim, pajak, diskon, voucher
- Notifikasi email/SMS

## Pertanyaan terbuka
Tidak ada. Empat default berikut dikonfirmasi PO saat G1:
- [DIKONFIRMASI] Model identitas pelanggan — default: **tamu dengan token keranjang**, tanpa akun.
- [DIKONFIRMASI] Retensi data pribadi — default: 2 tahun setelah order selesai, lalu anonimisasi.
- [DIKONFIRMASI] Batas keranjang — default: kuantitas 1..10 per produk, 20 produk berbeda.
- [DIKONFIRMASI] Batas waktu pembayaran — default: 15 menit (BR-4).

## Riwayat perubahan
| Tanggal | Perubahan | Dampak (AC/tugas/kontrak) | Disetujui |
|---|---|---|---|
| 2026-12-04 | Draf awal | — | — |
| 2026-12-04 | G1 disetujui PO dengan 4 default (tamu + token, retensi 2 tahun, batas 1..10/20 produk, 15 menit) | — | PO, 2026-12-04 11:19 WIB (dijawab langsung di sesi) |
| 2026-12-06 | Tafsir "tanpa 5xx" pada uji konkurensi (TC-002-17): 503 `UNAVAILABLE` (lock_timeout 500 ms) adalah respons yang aman diulang sesuai kontrak; test mengulang dengan key/event yang sama (maks 3×) dan hasil akhir harus sukses, status 5xx lain tetap gagal. Properti tanpa deadlock dijaga `stock.TestLockOrderedLocksInProductIDOrder`; batas retry menangkap deadlock sistematis | Test TC-002-17 | PO, 2026-12-06 16:15 WIB (di sesi) |
