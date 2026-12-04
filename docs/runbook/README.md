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

## Pembayaran & kedaluwarsa order (fitur 003)

### Alur
`POST /v1/orders/{id}/payments` (token keranjang + `Idempotency-Key`) → pembayaran `PENDING` dengan `provider_ref` dan `pay_url` simulasi → penyedia (fakepay) mengirim `POST /v1/webhooks/fakepay` bertanda tangan HMAC → `PAID`/`FAILED`/`MISMATCH`/`PAID_LATE`/`IGNORED`/`UNKNOWN_REFERENCE`. Order yang tidak dibayar 15 menit dikedaluwarsakan job dalam proses (tiap 30 s, ADR 0003) dan stoknya dilepas. Bayar ulang setelah `FAILED` wajib memakai **key baru** (key lama mengembalikan respons lama).

### Rahasia webhook `FAKEPAY_WEBHOOK_SECRET`
- Wajib, ≥ 32 byte; tanpa itu layanan tidak start (pesan error tidak memuat nilainya). Simpan di secret manager/env, tidak pernah di repo, tiket, atau chat. Lokal: `openssl rand -hex 32`.
- **Rotasi** (layanan hanya menerima satu rahasia): 1) buat rahasia baru; 2) ganti di penyedia dan di layanan pada jendela yang sama; 3) selama jendela, webhook bertanda tangan lama/baru dijawab 401 dan **dikirim ulang penyedia** (tidak ada event hilang selama penyedia mengulang); 4) pantau `webhook_result_total{result="invalid_signature"}` kembali ke garis dasar; 5) periksa tidak ada pembayaran `PENDING` yang macet: `SELECT count(*) FROM payments WHERE status = 'PENDING' AND created_at < now() - interval '20 minutes'`. Kandidat perbaikan: menerima dua rahasia sementara rotasi.
- Bila rahasia bocor: rotasi segera, lalu tinjau `webhook_events` sejak waktu bocor.

### Menangani respons
| Respons | Arti | Tindakan |
|---|---|---|
| 201 mulai bayar | Pembayaran `PENDING` dibuat, atau replay key yang sama | Arahkan pelanggan ke `pay_url` |
| 409 `ORDER_NOT_PAYABLE` | Order sudah dibayar, kedaluwarsa, atau lewat `expires_at` | Checkout ulang |
| 409 `PAYMENT_IN_PROGRESS` | Sudah ada pembayaran `PENDING`/`PAID` | Tunggu hasil webhook |
| 401 webhook `INVALID_SIGNATURE` | Tanda tangan/timestamp salah (rahasia beda, jam server melenceng > 5 menit, atau palsu) | Lihat rotasi; cek sinkronisasi jam (NTP) |
| 503 `UNAVAILABLE` | Kunci order/stok sibuk > 500 ms atau timeout | Mulai bayar: ulangi dengan key sama; webhook: penyedia mengirim ulang |
| 200 webhook | Diterima, termasuk duplikat, `UNKNOWN_REFERENCE`, `MISMATCH`, `PAID_LATE`, `IGNORED` (status sama agar tidak membocorkan keberadaan pembayaran) | Lihat `webhook_events.result` |

### Pengembalian dana manual (`PAID_LATE`, `MISMATCH`)
Uang pelanggan diterima tetapi order tidak `PAID` (G1). CS memproses refund di penyedia berdasarkan jumlah **yang benar-benar dibayar** (`webhook_events.amount`, migrasi 0005), lalu mencatat `payment_id` di tiket (tanpa data pribadi):
```sql
SELECT p.id AS payment_id, p.order_id, p.status, p.amount AS diharapkan, w.amount AS dibayar, w.currency, w.event_id, w.received_at
FROM payments p JOIN webhook_events w ON w.provider_ref = p.provider_ref AND w.result IN ('PAID_LATE', 'MISMATCH')
WHERE p.status IN ('PAID_LATE', 'MISMATCH') ORDER BY w.received_at;
```

### Job kedaluwarsa
- Log `expiry job` (jumlah per putaran), `expiry job skipped orders` (`order_id` yang dilewati), `expiry job failed` (dengan SQLSTATE).
- `expiry_job_skipped_total{reason="stock_busy"}`: baris stok sedang dipegang checkout/webhook; normal saat ramai, dicoba putaran berikutnya.
- `expiry_job_skipped_total{reason="stock_inconsistent"}` > 0: **perlu ops**. `reserved` lebih kecil dari kuantitas order yang akan dilepas (koreksi manual/bug). Bandingkan `reserved` dengan yang seharusnya (jumlah item order `PENDING_PAYMENT`), perbaiki lewat perubahan yang direview, lalu job melanjutkan sendiri:
```sql
SELECT s.product_id, s.reserved,
       coalesce(sum(oi.quantity) FILTER (WHERE o.status = 'PENDING_PAYMENT'), 0) AS seharusnya
FROM stock s LEFT JOIN order_items oi ON oi.product_id = s.product_id LEFT JOIN orders o ON o.id = oi.order_id
GROUP BY s.product_id, s.reserved
HAVING s.reserved <> coalesce(sum(oi.quantity) FILTER (WHERE o.status = 'PENDING_PAYMENT'), 0);
```
Catatan: di database load test, `loadtest/seed.sql` mengisi `reserved` acak tanpa order, sehingga query ini tidak bermakna di sana.
- `expiry_job_errors_total` naik terus atau order lewat waktu menumpuk (`SELECT count(*) FROM orders WHERE status = 'PENDING_PAYMENT' AND expires_at < now() - interval '1 minute'` harus ≈ 0): lihat log `expiry job failed`.
- **Kill switch** `EXPIRY_JOB_ENABLED=false` (restart): mematikan kedaluwarsa order **dan** retensi idempotency 24 jam. Selama aktif, stok order kedaluwarsa tetap terpesan (webhook PAID untuk order itu tetap diterima sebagai PAID, keputusan PO) dan `idempotency_keys` tumbuh. Nyalakan lagi secepatnya; putaran pertama mengejar sisa order.

### Metrik
`payment_start_total{result}`, `webhook_result_total{result}` (lonjakan `invalid_signature` = rotasi/serangan; `mismatch`/`paid_late` = antrean refund CS), `order_expired_total`, `idempotency_keys_deleted_total`, `expiry_job_skipped_total{reason}`, `expiry_job_errors_total`, `expiry_job_duration_seconds`.

## Skenario UAT ringan fitur 003 (PO, lewat HTTP)

Layanan lokal dengan `FAKEPAY_WEBHOOK_SECRET=$SECRET`. Buat order lewat C1–C5 (`ORDER` = `id` order, `TOKEN`). Fungsi kirim webhook bertanda tangan:
```sh
hook() { TS=$(date +%s); SIG=${2:-$(printf '%s.%s' "$TS" "$1" | openssl dgst -sha256 -hmac "$SECRET" -hex | awk '{print $NF}')}
  curl -s -i -X POST localhost:8080/v1/webhooks/fakepay -H 'Content-Type: application/json' \
    -H "X-Fakepay-Timestamp: $TS" -H "X-Fakepay-Signature: $SIG" -d "$1"; }
pay() { curl -s -i -X POST localhost:8080/v1/orders/$ORDER/payments -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $1"; }
```

| # | Langkah | Hasil yang diharapkan | AC |
|---|---|---|---|
| P1 | `pay uat-pay-0001` | 201 `PENDING`; simpan `provider_ref` → `REF`, `amount.amount` → `AMT` | AC-003-1 |
| P2 | Ulangi P1 | 201 dengan body identik | AC-003-1 |
| P3 | `hook "{\"event_id\":\"uat-1\",\"provider_ref\":\"$REF\",\"status\":\"PAID\",\"amount\":$AMT,\"currency\":\"IDR\"}"` lalu GET order (C8) | 200 `{"received":true}`; order `PAID` | AC-003-4 |
| P4 | P3 dengan tanda tangan palsu: tambahkan argumen kedua `$(printf '0%.0s' {1..64})` | 401 `INVALID_SIGNATURE` | AC-003-3 |
| P5 | Ulangi P3 persis; cek `available_stock` produk sebelum/sesudah | 200; stok tidak berubah lagi | AC-003-7 |
| P6 | Order baru (C1–C5), `pay uat-pay-0002`, `hook` PAID dengan `amount` = AMT − 1 | 200; order tetap `PENDING_PAYMENT`; muncul di query refund sebagai `MISMATCH` | AC-003-5 |
| P7 | Order baru, `pay uat-pay-0003`, `hook` status `FAILED`, lalu `pay uat-pay-0004` | 200; pembayaran baru 201 | AC-003-6 |
| P8 | Order baru, `pay uat-pay-0005`; `psql … -c "UPDATE orders SET expires_at = now() - interval '1 minute' WHERE id = '$ORDER'"`; tunggu ≤ 30 s; GET order | `EXPIRED`; `available_stock` produk naik kembali | AC-003-10 |
| P9 | `hook` PAID untuk pembayaran P8 (event baru) | 200; order tetap `EXPIRED`; muncul di query refund sebagai `PAID_LATE` | AC-003-8 |

## Load test

`BASE_URL=http://127.0.0.1:8080 k6 run loadtest/catalog.js` lalu `… loadtest/checkout.js`, lalu `psql -f loadtest/seed-payments.sql` dan `FAKEPAY_WEBHOOK_SECRET=<sama dengan layanan> … loadtest/webhook.js` (k6 v2.4.0). Di CI: workflow `load` (tiap malam, manual, dan PR yang menyentuh katalog/keranjang/order/pembayaran/stok/migrasi; rahasia webhook dibuat per run). Ambang katalog: p95 daftar dan detail < 200 ms. Ambang checkout: p95 < 500 ms, keranjang p95 < 200 ms, `/readyz` 100% sehat selama beban, tanpa oversell, tanpa data pribadi di log. Keduanya: 0 request gagal, 0 iterasi terbuang. Ambang webhook: p95 < 200 ms untuk 50 webhook/detik × 60 s, 3.000 pembayaran `PAID` tepat sekali, `/readyz` 100%.
