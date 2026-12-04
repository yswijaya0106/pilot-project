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

## Load test

`BASE_URL=http://127.0.0.1:8080 k6 run loadtest/catalog.js` (k6 v2.4.0). Di CI: workflow `load` (tiap malam, manual, dan PR yang menyentuh katalog). Ambang: p95 daftar dan detail < 200 ms, 0 request gagal, 0 iterasi terbuang.
