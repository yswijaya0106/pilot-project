# Plan 002 — Keranjang & checkout

Status: **disetujui tech lead 2026-12-04 11:24 WIB** (dijawab langsung di sesi): ADR 0002, risiko diterima (tanpa enkripsi kolom dan tanpa rate limit untuk pilot), `lock_timeout` 2 s, respons idempotency di tabel yang sama, respons checkout tanpa data pelanggan.

## Ringkasan pendekatan
Dua modul baru: `internal/cart` (keranjang tamu + token) dan `internal/order` (checkout, order, riwayat status). Checkout adalah satu transaksi PostgreSQL yang (1) mencatat idempotency key, (2) mengunci keranjang, (3) mengunci baris stok berurutan dan memesan stok (ADR 0002), (4) membuat order dengan harga snapshot + riwayat status, (5) menandai keranjang `CHECKED_OUT` dan menyimpan respons untuk idempotency. Lapisan service diperkenalkan di `order` karena kini ada orkestrasi transaksi lintas tabel (ditunda dari plan 001).

## Komponen yang berubah
| Komponen | Perubahan | Risiko |
|---|---|---|
| `migrations/0002_cart_order.sql` | Tabel `carts`, `cart_items`, `orders`, `order_items`, `order_status_history` (append-only via trigger), `idempotency_keys` | Sedang: skema baru, data pribadi |
| `internal/cart` | Token (buat, hash, bandingkan waktu-konstan), repository, handler `POST /v1/carts`, `GET /v1/carts/{id}`, `PUT /v1/carts/{id}/items/{product_id}` | Sedang |
| `internal/order` | Validasi pelanggan, service checkout (transaksi), repository, handler `POST /v1/carts/{id}/checkout`, `GET /v1/orders/{id}` | **Tinggi**: konkurensi, uang, data pribadi |
| `internal/platform/httpx` | Batas ukuran body 16 KB; helper baca token `Authorization: Bearer` | Rendah |
| `internal/platform/apperr` | Kode baru: `CART_NOT_FOUND`, `CART_CHECKED_OUT`, `CART_LIMIT_EXCEEDED`, `OUT_OF_STOCK`, `ORDER_NOT_FOUND`, `IDEMPOTENCY_KEY_REUSED`, `REQUEST_IN_PROGRESS` | Rendah |
| `cmd/api` | Rute cart & order | Rendah |
| `loadtest/checkout.js`, workflow `load` | Skenario AC-002-15 | Rendah |
<!-- Graf kode (4.4) belum dipakai proyek ini; dampak dihitung manual: catalog tidak berubah, stok hanya ditulis oleh order -->

## Alur data
- **Token:** `POST /v1/carts` → 32 byte `crypto/rand` → token base64url dikembalikan sekali; disimpan `sha256(token)`. Setiap akses: ambil keranjang by `id`, bandingkan hash dengan `subtle.ConstantTimeCompare`; tidak cocok/tidak ada → 404 `CART_NOT_FOUND`.
- **Keranjang:** `PUT …/items/{product_id}` = upsert kuantitas (0 = hapus) dalam satu transaksi kecil yang mengunci baris keranjang (`FOR UPDATE`) untuk menegakkan batas 20 produk dan status `OPEN`.
- **Checkout:** lihat LLD.

## Kontrak (link ke contracts/)
`contracts/cart-order.yaml` (OpenAPI 3.1). Divalidasi otomatis oleh contract test sejak ditulis (pelajaran F15).

## Alternatif yang dipertimbangkan & alasan memilih
| Alternatif | Keputusan |
|---|---|
| Reservasi stok tanpa kunci eksplisit / optimistic / antrean | Ditolak, lihat ADR 0002 |
| Idempotency key global | Ditolak: key dicakup per keranjang (`PRIMARY KEY (cart_id, key)`), sehingga key milik klien lain tidak bisa bertabrakan atau dibaca |
| Simpan respons idempotency di Redis | Ditolak: tabel di transaksi yang sama menjamin "order dibuat ⇔ respons tersimpan" tanpa komponen baru |
| JWT untuk keranjang tamu | Ditolak: token buram + hash lebih sederhana, bisa dicabut, tanpa kunci tanda tangan untuk dikelola |
| Enkripsi kolom data pribadi (pgcrypto) | Ditunda: kunci enkripsi butuh manajemen kunci; enkripsi at-rest diserahkan ke penyimpanan database di lingkungan nyata. Dicatat sebagai risiko diterima di threat model |
| Tabel riwayat status dengan REVOKE UPDATE/DELETE | Diganti trigger yang menolak UPDATE/DELETE: berlaku untuk role apa pun, termasuk role pemilik di CI |

## Rencana test (per jenis, lihat 7.2; sebut AC/TC yang diuji; link test-cases.md)
| Jenis | Cakupan | AC |
|---|---|---|
| Unit | Token (panjang, keunikan, hash, bandingkan), validasi kuantitas/pelanggan/idempotency key, hash kanonik body checkout, kalkulasi total | 002-1, -4, -9, -11 |
| Integration (PostgreSQL) | Keranjang CRUD + batas, akses token salah, checkout sukses, stok kurang (tanpa perubahan `reserved`), snapshot harga, idempotency ulang/beda isi, riwayat status + trigger | 002-2..-7, -9, -13, -14 |
| Konkurensi (PostgreSQL) | 50 checkout bersamaan pada stok 10 (tepat 10 sukses); 2 checkout bersamaan dengan key sama (1 order); keranjang dengan produk beririsan dalam urutan terbalik (tanpa deadlock) | 002-8, -10 |
| Keamanan | Pemindaian keluaran log saat checkout: tidak ada nama/email/telepon/alamat sintetis; header `Authorization` tidak tercatat | 002-12 |
| Contract | Respons nyata vs `cart-order.yaml` | 002-1, -5, -6, -7, -14 |
| Load (terjadwal/manual) | k6: 50 checkout/detik × 60 s | 002-15 |
`test-cases.md` disusun di fase 4 setelah plan disetujui.

## Efisiensi & anggaran sumber daya (1.2; wajib bila menyentuh service, DB, atau data besar)
| Aspek | Keputusan |
|---|---|
| Volume & pertumbuhan data/trafik | 50.000 order/bulan; 50 checkout/detik puncak; keranjang terbengkalai dihapus setelah 30 hari (job di fitur 003) |
| Query baru + index (EXPLAIN untuk tabel besar) | `cart_items` PK `(cart_id, product_id)`; `orders` UNIQUE `cart_id`; `order_items` PK `(order_id, product_id)`; `order_status_history` index `(order_id, id)`; `idempotency_keys` PK `(cart_id, key)`. Checkout: ±7 statement dalam 1 transaksi, insert order_items/riwayat lewat satu `INSERT … SELECT` (tanpa N+1). `EXPLAIN` lock stok dilampirkan di PR implementasi |
| Pool DB & timeout (acquire/query) | Pool tetap 10; transaksi checkout target < 20 ms; `statement_timeout` 1 s; `lock_timeout` **500 ms** di transaksi checkout (harus < `statement_timeout`; semula 2 s, dikoreksi setelah review keamanan T3) |
| Panggilan keluar: timeout, retry, circuit breaker | Tidak ada |
| Cache: ukuran maks, TTL, invalidasi | Tidak ada |
| Memori: streaming/paginasi, struktur berbatas | Body ≤ 16 KB; keranjang ≤ 20 item; respons idempotency tersimpan ≤ 16 KB |
| Async/antrean: idempotensi, DLQ, konkurensi | Idempotency key per keranjang; tidak ada antrean |

## Dampak operasional (monitoring, alert, feature flag, rollout, rollback/kill switch)
- Metrik route yang sudah ada mencakup endpoint baru; tambahan counter `checkout_result_total{result="created|out_of_stock|replayed|conflict"}`.
- Log `INFO` per checkout berhasil hanya berisi `order_id`, `cart_id`, jumlah item, total (tanpa data pribadi).
- Rollback = revert PR + migrasi 0002 bersifat aditif (tabel baru saja), tidak menyentuh tabel 001.

<!-- Wajib untuk tingkat Besar -->
## Desain detail (LLD)

### Alur checkout (sukses dan gagal)
```mermaid
sequenceDiagram
  participant C as Klien
  participant H as order.Handler
  participant S as order.Service
  participant DB as PostgreSQL
  C->>H: POST /v1/carts/{id}/checkout (Bearer token, Idempotency-Key, body)
  H->>H: validasi key, body ≤ 16 KB, data pelanggan
  H->>S: Checkout(cartID, token, key, input)
  S->>DB: BEGIN; SET LOCAL lock_timeout = '2s'
  S->>DB: INSERT idempotency_keys (cart_id, key, request_hash, IN_PROGRESS) ON CONFLICT DO NOTHING
  alt key sudah ada
    S->>DB: SELECT status, request_hash, response
    S-->>H: COMPLETED + hash sama → respons tersimpan (replay) · hash beda → IDEMPOTENCY_KEY_REUSED · IN_PROGRESS → REQUEST_IN_PROGRESS
  else key baru
    S->>DB: SELECT cart … FOR UPDATE (verifikasi hash token, status OPEN)
    S->>DB: SELECT stock … WHERE product_id = ANY($1) ORDER BY product_id FOR UPDATE
    alt ada item kurang / produk nonaktif
      S->>DB: ROLLBACK
      S-->>H: OUT_OF_STOCK + daftar kekurangan
    else cukup
      S->>DB: UPDATE stock SET reserved = reserved + qty (satu statement)
      S->>DB: INSERT orders (snapshot total, expires_at = now() + 15 min)
      S->>DB: INSERT order_items SELECT … FROM cart_items JOIN products (snapshot sku, nama, harga)
      S->>DB: INSERT order_status_history (NULL → PENDING_PAYMENT, 'checkout')
      S->>DB: UPDATE carts SET status = CHECKED_OUT
      S->>DB: UPDATE idempotency_keys SET COMPLETED, response = …
      S->>DB: COMMIT
      S-->>H: order
    end
  end
  H-->>C: 201 / 409 / 422
```
Dua checkout bersamaan dengan key sama: `INSERT … ON CONFLICT` transaksi kedua menunggu sampai transaksi pertama commit, lalu membaca baris `COMPLETED` dan me-replay respons (AC-002-10). Bila transaksi pertama rollback, baris hilang dan transaksi kedua bisa melanjutkan sebagai key baru.

### Model data & migrasi
```sql
carts(id uuid PK, token_hash bytea UNIQUE NOT NULL, status text CHECK IN ('OPEN','CHECKED_OUT'), created_at, updated_at)
cart_items(cart_id FK→carts ON DELETE CASCADE, product_id FK→products, quantity int CHECK 1..10, PK(cart_id, product_id))
orders(id uuid PK, cart_id uuid UNIQUE FK→carts, status text CHECK IN ('PENDING_PAYMENT','PAID','EXPIRED','CANCELLED'),
       total_amount bigint CHECK ≥ 0, currency char(3) CHECK = 'IDR',
       customer_name text, customer_email text, customer_phone text, shipping_address text,   -- data pribadi
       expires_at timestamptz, created_at timestamptz)
order_items(order_id FK→orders, product_id, sku, name, unit_price bigint, quantity int, PK(order_id, product_id))
order_status_history(id bigserial PK, order_id FK→orders, from_status text NULL, to_status text, reason text, created_at)
  + trigger BEFORE UPDATE OR DELETE → RAISE EXCEPTION (append-only, AC-002-13)
idempotency_keys(cart_id FK→carts, key text, request_hash bytea, status text CHECK IN ('IN_PROGRESS','COMPLETED'),
                 response_status int, response_body jsonb, created_at, PK(cart_id, key))
```
Migrasi aditif (expand); tidak mengubah tabel 001. Backfill tidak diperlukan.

### State machine order
| Dari | Ke | Dipicu oleh | Fitur |
|---|---|---|---|
| — | `PENDING_PAYMENT` | Checkout berhasil | 002 |
| `PENDING_PAYMENT` | `PAID` | Webhook pembayaran terverifikasi | 003 |
| `PENDING_PAYMENT` | `EXPIRED` | Job kedaluwarsa (lepas `reserved`) | 003 |
| `PENDING_PAYMENT` | `CANCELLED` | Pembatalan oleh sistem/CS | 003 |
Status akhir: `PAID`, `EXPIRED`, `CANCELLED`. Setiap transisi = satu baris riwayat.

### Kontrak error
| Kode | HTTP | Kapan | Aman diulang? |
|---|---|---|---|
| `VALIDATION_ERROR` | 400 | Input tidak valid (daftar field, tanpa nilai) | Tidak, perbaiki input |
| `CART_NOT_FOUND` | 404 | Keranjang tidak ada atau token salah | Tidak |
| `PRODUCT_NOT_FOUND` | 404 | Menambah produk tidak ada/nonaktif | Tidak |
| `CART_LIMIT_EXCEEDED` | 409 | Produk ke-21 | Tidak |
| `CART_CHECKED_OUT` | 409 | Mengubah keranjang setelah checkout | Tidak |
| `OUT_OF_STOCK` | 409 | Stok kurang (termasuk produk dinonaktifkan setelah masuk keranjang, stok dianggap 0) | Ya, setelah mengubah keranjang |
| `IDEMPOTENCY_KEY_REUSED` | 422 | Key sama, isi beda | Tidak, pakai key baru |
| `REQUEST_IN_PROGRESS` | 409 | Key sama sedang diproses | Ya, dengan key yang sama |
| `ORDER_NOT_FOUND` | 404 | Order tidak ada atau token salah | Tidak |
| `UNAVAILABLE` | 503 | Timeout (termasuk `lock_timeout`) | Ya, dengan key yang sama |

## Threat model (STRIDE ringkas)
| Aset/alur | Ancaman | Mitigasi | Test/verifikasi |
|---|---|---|---|
| Token keranjang | **S**: menebak/mencuri token untuk membaca order & data pribadi orang lain | 256-bit acak; hanya hash disimpan; banding waktu-konstan; 404 seragam; token tidak pernah di log (header `Authorization` tidak dicatat, redaksi L7) | AC-002-2, -12, -14; unit token |
| Harga & total | **T**: klien mengirim harga sendiri | Harga selalu dari DB saat checkout (snapshot); body checkout tidak memuat harga | AC-002-6; contract (body tanpa harga) |
| Stok | **T**/**D**: oversell lewat race; deadlock | Row lock berurutan dalam transaksi (ADR 0002); keranjang dikunci `FOR NO KEY UPDATE` (kompatibel dengan kunci FK idempotency); `lock_timeout` 500 ms → 503 aman diulang | AC-002-8, test produk beririsan, test keranjang sama + key berbeda, test tunggu kunci → 503 |
| Riwayat status | **R**: status diubah tanpa jejak | Append-only via trigger; `trace_id` di log | AC-002-13 |
| Data pribadi pelanggan | **I**: bocor lewat log, pesan error, atau IDOR | Tidak di log (test pemindai log); `Customer` dan `CheckoutInput` tersensor lewat `String`/`LogValue`; `GET /v1/orders/{id}` memakai `Cache-Control: no-store` (cache browser/proxy); karakter format tak terlihat (Cf) ditolak; error validasi menyebut field, bukan nilai; order hanya untuk pemegang token; retensi 2 tahun | AC-002-11, -12, -14 |
| Data pribadi at-rest | **I**: dump database | **Risiko diterima** untuk pilot: tanpa enkripsi kolom; di lingkungan nyata wajib enkripsi penyimpanan + akses DB terbatas | Catatan di runbook |
| Endpoint publik | **D**: spam keranjang/checkout, body besar | Body ≤ 16 KB; batas item; `statement_timeout`; rate limit **belum** (risiko diterima, dicatat untuk lingkungan nyata) | Unit batas body |
| Pool koneksi | **D**: checkout ke produk laris memegang koneksi sampai 500 ms; 10 checkout bersamaan menghabiskan pool sehingga katalog, keranjang, dan `/readyz` ikut timeout | **Risiko diterima** untuk pilot (review keamanan T3, saran 3); di lingkungan nyata: batasi checkout bersamaan per instance di bawah `MaxConns` atau pisahkan koneksi readiness | Load test T5 memantau `/readyz` |
| Idempotency key | **I**/**T**: memakai key milik klien lain | Key dicakup per keranjang; replay hanya untuk pemegang token yang sama | AC-002-9 |
| Hak akses | **E**: tidak ada endpoint admin di fitur ini | — | — |

## Klasifikasi data
| Data | Kategori | Disimpan di | Log/telemetri? | Retensi |
|---|---|---|---|---|
| Nama, email, telepon, alamat pelanggan | Data pribadi | `orders` | **Tidak** (hanya ukuran respons `http.response.body.size` di access log, sebagai metadata) | 2 tahun setelah order selesai, lalu anonim |
| Token keranjang | Rahasia | Hanya hash di `carts.token_hash` | Tidak | Selama keranjang/order ada |
| ID keranjang, ID order, jumlah item, total | Internal | `carts`, `orders` | Ya (`order_id`, `cart_id`, total) | Mengikuti order |
| Isi keranjang | Internal | `cart_items` | Tidak | 30 hari bila tidak di-checkout |
| Respons idempotency | Internal (order tanpa data pribadi: respons checkout sengaja tidak memuat data pelanggan) | `idempotency_keys.response_body` | Tidak | 24 jam (dibersihkan job fitur 003) |
| Riwayat status | Internal, audit | `order_status_history` | Tidak | Sama dengan order |

## Keputusan yang diminta dari tech lead
1. Setujui ADR 0002 (row lock berurutan).
2. Setujui risiko diterima: tanpa enkripsi kolom dan tanpa rate limit untuk pilot.
3. Setujui `lock_timeout` 2 s dan respons idempotency disimpan di tabel yang sama transaksinya.
