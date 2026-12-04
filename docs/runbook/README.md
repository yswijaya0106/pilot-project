# Runbook pilot-order

Prosedur operasi dan insiden. Postmortem disimpan di `docs/runbook/postmortem/YYYY-MM-DD-judul.md` (template standar 12.13).

## Menjalankan lokal

Prasyarat: Go sesuai `go.mod` (`GOTOOLCHAIN=auto` mengunduhnya otomatis) dan PostgreSQL 17+.

```bash
cp .env.example .env            # sesuaikan DATABASE_URL
createdb pilot
set -a; . ./.env; set +a
make run                        # migrasi dijalankan otomatis saat startup
curl localhost:8080/readyz      # {"status":"ready"}
```

Data contoh: `psql "$DATABASE_URL" -f loadtest/seed.sql` (1.000 produk sintetis `LT-*`, aman dijalankan ulang).

## Endpoint operasional

| Endpoint | Arti | Tindakan bila gagal |
|---|---|---|
| `GET /healthz` | Proses hidup | Tidak 200 → proses macet; restart |
| `GET /readyz` | Database bisa di-ping ≤ 1 s | 503 → jangan kirim trafik ke instance ini; lihat di bawah |
| `GET /metrics` | Metrik Prometheus (latency per route, memori, goroutine) | Saat ini publik di port API; pindahkan ke port internal sebelum ada lingkungan nyata |

### `/readyz` mengembalikan 503

1. Cek database: `pg_isready -d "$DATABASE_URL"`.
2. Cek pool penuh: metrik `http_request_duration_seconds` naik bersamaan di semua route, log `request timeout` (WARN) bertambah.
3. Total koneksi semua instance (`DB_MAX_CONNS` × jumlah instance) harus < `max_connections` PostgreSQL dikurangi cadangan admin (standar 1.2).
4. Instance pulih sendiri saat database kembali; tidak perlu restart (diuji di TC-001-17).

### Mencari log satu request

Setiap respons membawa header `traceparent: 00-<trace_id>-<span_id>-01`. Cari `"trace_id":"<trace_id>"` di log: ada tepat satu baris `http request` per request, plus log `ERROR`/`WARN` terkait bila ada.

## Skenario UAT ringan (PO, lewat HTTP)

Jalankan setelah `loadtest/seed.sql`. Hasil dicatat di issue rilis.

| # | Langkah | Hasil yang diharapkan | AC |
|---|---|---|---|
| U1 | `curl 'localhost:8080/v1/products?limit=5'` | 5 produk terbaru (`LT-1000` … `LT-0996`), `next_cursor` terisi | AC-001-1 |
| U2 | Ulangi dengan `&cursor=<next_cursor dari U1>` | 5 produk berikutnya (`LT-0995` …), tanpa duplikat | AC-001-2 |
| U3 | `curl 'localhost:8080/v1/products?limit=500'` | 400 `VALIDATION_ERROR` | AC-001-3 |
| U4 | `curl localhost:8080/v1/products/<id dari U1>` | Detail dengan `price.currency` = `IDR` dan `available_stock` ≥ 0 | AC-001-5, AC-001-7 |
| U5 | `curl localhost:8080/v1/products/00000000-0000-4000-8000-000000000000` | 404 `PRODUCT_NOT_FOUND` | AC-001-6 |

## Keranjang & checkout (fitur 002)

### Alur
`POST /v1/carts` → token rahasia (sekali saja; hanya hash di DB) → `PUT /v1/carts/{id}/items/{product_id}` dengan `Authorization: Bearer <token>` → `POST /v1/carts/{id}/checkout` dengan header `Idempotency-Key` → `GET /v1/orders/{id}` (data pelanggan, `Cache-Control: no-store`).

### Menangani respons checkout
| Respons | Arti | Tindakan klien / operator |
|---|---|---|
| 201 | Order dibuat, atau replay order yang sama untuk key + isi yang sama | — |
| 409 `OUT_OF_STOCK` | Stok kurang; `shortages` berisi produk dan stok tersedia; tidak ada stok yang dipesan | Ubah keranjang, checkout lagi |
| 409 `CART_CHECKED_OUT` | Keranjang sudah checkout (mis. klik ganda dengan key berbeda) | Ambil order lewat key semula / `GET /v1/orders/{id}` |
| 409 `REQUEST_IN_PROGRESS` | Key yang sama sedang diproses | Ulangi dengan **key yang sama** |
| 422 `IDEMPOTENCY_KEY_REUSED` | Key dipakai untuk isi berbeda | Pakai key baru |
| 503 `UNAVAILABLE` | Menunggu kunci stok > 500 ms (produk sangat laris) atau timeout | Ulangi dengan **key yang sama**; bila sering: lihat metrik di bawah |

### Metrik dan sinyal
- `checkout_result_total{result}`: `created`, `replayed`, `out_of_stock`, `conflict`, `not_found`, `invalid`, `error`. Lonjakan `error` = 503/timeout atau gangguan DB.
- `/readyz` 503 bersamaan dengan lonjakan checkout = pool koneksi habis oleh antrean kunci stok (risiko diterima di threat model; di lingkungan nyata batasi checkout bersamaan per instance).
- Stok: `SELECT count(*) FROM stock WHERE reserved > on_hand` harus 0. `reserved` baru dilepas oleh job kedaluwarsa di fitur 003.

### Data pribadi
Nama, email, telepon, alamat hanya di tabel `orders` dan respons `GET /v1/orders/{id}` untuk pemegang token. Tidak pernah di log (diuji TC-002-24 dan diperiksa di workflow `load`). Jangan menyalin data order ke tiket/chat; rujuk `order_id`.

## Skenario UAT ringan fitur 002 (PO, lewat HTTP)

Siapkan: `TOKEN`, `CART` dari langkah C1; `P1`, `P2` = dua `id` dari `GET /v1/products?limit=2`. Header checkout: `-H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: uat-0001" -H "Content-Type: application/json"`. Body checkout: `{"customer":{"name":"Uji PO","email":"po@example.test","phone":"081234567890"},"shipping_address":"Jl. Uji No. 1, Jakarta"}`.

| # | Langkah | Hasil yang diharapkan | AC |
|---|---|---|---|
| C1 | `curl -X POST localhost:8080/v1/carts` | 201; simpan `id` → `CART`, `token` → `TOKEN` | AC-002-1 |
| C2 | `curl localhost:8080/v1/carts/$CART` (tanpa token) | 404 `CART_NOT_FOUND` | AC-002-2 |
| C3 | PUT `P1` qty 2 dan `P2` qty 1 dengan token, lalu GET keranjang | `total` = 2 × harga P1 + harga P2 | AC-002-3, -5 |
| C4 | PUT `P1` qty 11 | 400 `VALIDATION_ERROR`, `fields` = `["quantity"]` | AC-002-4 |
| C5 | Checkout dengan header dan body di atas | 201 `PENDING_PAYMENT`, `expires_at` ≈ 15 menit lagi, tanpa data pelanggan di respons | AC-002-6 |
| C6 | Ulangi C5 persis | 201 dengan body identik | AC-002-9 |
| C7 | Ulangi C5 dengan alamat berbeda, key sama | 422 `IDEMPOTENCY_KEY_REUSED` | AC-002-9 |
| C8 | `curl localhost:8080/v1/orders/<id dari C5> -H "Authorization: Bearer $TOKEN" -i` | 200 dengan data pelanggan dan header `Cache-Control: no-store` | AC-002-14 |
| C9 | C8 tanpa header Authorization | 404 `ORDER_NOT_FOUND` | AC-002-14 |

## Load test

`BASE_URL=http://127.0.0.1:8080 k6 run loadtest/catalog.js` lalu `… loadtest/checkout.js` (k6 v2.4.0). Di CI: workflow `load` (tiap malam, manual, dan PR yang menyentuh katalog/keranjang/order). Ambang katalog: p95 daftar dan detail < 200 ms. Ambang checkout: p95 < 500 ms, keranjang p95 < 200 ms, `/readyz` 100% sehat selama beban, tanpa oversell, tanpa data pribadi di log. Keduanya: 0 request gagal, 0 iterasi terbuang.
