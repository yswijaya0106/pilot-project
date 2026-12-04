# Plan 001 — Katalog & stok

Status: **disetujui tech lead 2026-12-04** (semua dependency, penundaan SDK OpenTelemetry dan lapisan service, pool maks 10). G1 spec 001 disetujui di hari yang sama.

## Ringkasan pendekatan
Bangun walking skeleton layanan (config, logging, pool DB, migrasi, middleware, health/readiness) lalu modul `catalog` dengan dua endpoint baca. Satu query join per request (produk + stok), paginasi keyset dengan cursor buram (opaque). Tanpa lapisan service terpisah: handler → repository, karena belum ada logika bisnis selain perhitungan stok tersedia (KISS/YAGNI, standar 1.1).

## Komponen yang berubah
| Komponen | Perubahan | Risiko |
|---|---|---|
| `cmd/api/main.go` | Baru: wiring config, logger, pool, router, graceful shutdown | Rendah |
| `internal/platform/config` | Baru: baca env (`DATABASE_URL`, `HTTP_ADDR`, `LOG_LEVEL`, `DB_MAX_CONNS`) dengan validasi saat startup | Rendah |
| `internal/platform/logging` | Baru: `slog` JSON, redaksi, logger di context (skill `logging`) | Rendah |
| `internal/platform/db` | Baru: `pgxpool` dengan timeout; runner migrasi SQL tertanam (`embed`) | Sedang: ukuran pool |
| `internal/platform/httpx` | Baru: middleware trace (`traceparent`), access log (L10), recover, timeout; helper JSON & error | Sedang: semua request lewat sini |
| `internal/platform/apperr` | Baru: kode error standar (`VALIDATION_ERROR`, `PRODUCT_NOT_FOUND`, `INTERNAL`) | Rendah |
| `internal/catalog` | Baru: domain `Product`, repository SQL, handler, cursor | Sedang |
| `migrations/0001_catalog.sql` | Baru: tabel `products`, `stock`, index | Rendah (tabel baru) |
| `Makefile`, `.env.example`, `Dockerfile`, `.golangci.yml` | Baru | Rendah |

## Alur data
`GET /v1/products?limit&cursor` → middleware (trace → recover → timeout 2 s → access log) → `catalog.Handler.List` validasi `limit`/`cursor` → `Repository.ListActive(ctx, after, limit+1)` satu query → hitung `available_stock` → JSON `{items, next_cursor}`.

Query (satu round trip; `limit+1` untuk mengetahui ada halaman berikutnya tanpa query `COUNT`):
```sql
SELECT p.id, p.sku, p.name, p.description, p.price_amount, p.currency, p.created_at,
       GREATEST(s.on_hand - s.reserved, 0) AS available
FROM products p JOIN stock s ON s.product_id = p.id
WHERE p.active AND (p.created_at, p.id) < ($1, $2)   -- klausa ini dihilangkan untuk halaman pertama
ORDER BY p.created_at DESC, p.id DESC
LIMIT $3;
```

## Kontrak (link ke contracts/)
`contracts/catalog.yaml` (OpenAPI 3.1): `GET /v1/products`, `GET /v1/products/{id}`, `GET /healthz`, `GET /readyz`, skema `Error`.

## Alternatif yang dipertimbangkan & alasan memilih
| Alternatif | Keputusan |
|---|---|
| Paginasi offset (`?page=`) | Ditolak: item terlewat/duplikat bila ada insert di antara panggilan (AC-001-2) dan makin lambat di halaman dalam |
| Stok sebagai kolom di `products` | Ditolak: fitur 002 akan mengunci baris stok saat reservasi; tabel terpisah mengurangi kontensi pada baris produk |
| Lapisan service + interface repository | Ditolak untuk sekarang: satu implementasi, tanpa logika bisnis (YAGNI); diperkenalkan di 002 bila checkout membutuhkannya |
| Library migrasi (goose/golang-migrate) | Ditolak: runner ±40 baris dengan `embed` + tabel `schema_migrations` cukup untuk satu layanan; satu dependency lebih sedikit |
| SDK OpenTelemetry penuh | Ditunda: AC-001-10 cukup dengan parsing/pembuatan `traceparent` di middleware; SDK ditambahkan saat ada collector |

## Dependency baru (butuh approval tech lead, standar 8)
| Paket | Versi | Alasan | Alternatif |
|---|---|---|---|
| `github.com/jackc/pgx/v5` | v5.13.0 | Driver + pool PostgreSQL (wajib) | `database/sql` + `lib/pq`: `lib/pq` maintenance mode |
| `github.com/getkin/kin-openapi` | v0.153.0 | **Test saja**: memvalidasi respons terhadap `contracts/catalog.yaml` (contract test) | Assertion manual per field: kontrak dan test bisa menyimpang tanpa ketahuan |
| `github.com/prometheus/client_golang` | v1.25.0 | Metrik latency/error per route (constitution 5) | `expvar`: tanpa histogram latency |
| k6 (`grafana/k6` image, v2.4.0) | — | Load test AC-001-9, hanya di workflow terjadwal/manual | Tanpa load test: AC-001-9 tidak terbukti |

## Rencana test (per jenis, lihat 7.2; sebut AC/TC yang diuji; link test-cases.md)
| Jenis | Cakupan | AC |
|---|---|---|
| Unit | Encode/decode cursor (valid, rusak, kedaluwarsa format), validasi `limit`, perhitungan `available_stock` (nilai batas 0, sama, lebih) | 001-3, 001-7 |
| Integration (PostgreSQL nyata di CI, data per test di schema/transaksi terpisah) | Repository + handler lewat `httptest`: urutan, paginasi dengan insert di tengah, nonaktif, 404/400, penghitung query (`pgx` tracer) | 001-1..001-8 |
| Contract | Respons diverifikasi terhadap `contracts/catalog.yaml` | 001-5, 001-6 |
| Middleware | Satu access log per request, `trace_id` dari `traceparent`, recover menghasilkan 500 + satu log error | 001-10 |
| Readiness | `/readyz` 503 saat pool tidak bisa ping (DB dihentikan di test), 200 setelah pulih | 001-11 |
| Load (terjadwal/manual) | k6: 200 rps × 60 s, 1.000 produk, ambang `p(95)<200` dan `http_req_failed==0` | 001-9 |

`test-cases.md` disusun di fase 4 setelah plan disetujui (`/test-cases 001-katalog-stok`).

## Efisiensi & anggaran sumber daya (1.2; wajib bila menyentuh service, DB, atau data besar)
| Aspek | Keputusan |
|---|---|
| Volume & pertumbuhan data/trafik | ±1.000 produk; 200 rps puncak (baseline awal) |
| Query baru + index (EXPLAIN untuk tabel besar) | Satu query join per request; index parsial `products (created_at DESC, id DESC) WHERE active`; `stock` PK `product_id`. `EXPLAIN ANALYZE` dengan 1.000 baris dilampirkan di PR implementasi |
| Pool DB & timeout (acquire/query) | `pgxpool` maks 10, min 2; acquire timeout 1 s; `statement_timeout` 1 s; max conn lifetime 30 m; health check 30 s |
| Panggilan keluar: timeout, retry, circuit breaker | Tidak ada panggilan keluar selain DB |
| Cache: ukuran maks, TTL, invalidasi | Tidak ada cache (YAGNI); dinilai ulang bila AC-001-9 gagal |
| Memori: streaming/paginasi, struktur berbatas | `limit` maks 100; body request tidak dibaca (GET); `http.Server` dengan `ReadHeaderTimeout` 5 s, `IdleTimeout` 60 s |
| Async/antrean: idempotensi, DLQ, konkurensi | Tidak ada |

## Dampak operasional (monitoring, alert, feature flag, rollout, rollback/kill switch)
- Metrik: `http_request_duration_seconds` (histogram per route & status), `db_pool_acquire_wait`; access log per request.
- Graceful shutdown: berhenti menerima, tunggu request berjalan ≤ 10 s, tutup pool.
- Tanpa feature flag (fitur baru, belum dipakai klien). Rollback = revert PR.
- Runbook: cara menjalankan lokal dan arti `/readyz` 503 ditulis di `docs/runbook/`.

## Keputusan yang diminta dari tech lead
1. Setujui 3 dependency Go + k6 di atas (atau tolak per baris).
2. Setujui penundaan SDK OpenTelemetry dan lapisan service.
3. Setujui baseline pool (maks 10) dan timeout.
