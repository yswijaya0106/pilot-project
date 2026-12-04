# Plan 003 — Pembayaran (webhook simulasi) dan kedaluwarsa order

Status: **disetujui tech lead 2026-12-04 15:00 WIB** (di sesi): ADR 0003, urutan kunci order → pembayaran → stok, refactor `internal/stock`, risiko diterima tanpa rate limit webhook. G1 spec 003 disetujui di hari yang sama.

## Ringkasan pendekatan
Modul baru `internal/payment`: mulai pembayaran (intent lokal `fakepay`), terima webhook bertanda tangan HMAC, dan job kedaluwarsa berkala. Semua perubahan status pembayaran/order/stok terjadi dalam satu transaksi dengan **urutan kunci tetap: order → pembayaran → stok (berurutan per `product_id`)** di semua jalur (mulai bayar, webhook, job), sehingga tidak ada deadlock antarjalur. Kunci stok berurutan dipindah ke paket bersama `internal/stock` dan dipakai juga oleh checkout (catatan ADR 0002).

## Pekerjaan pendukung (walking skeleton, platform, refactor yang dibutuhkan; bukan requirement)
- `internal/stock`: helper `LockOrdered` + `Reserve`/`Release`/`Sell` dipakai checkout (refactor tanpa perubahan perilaku) dan pembayaran.
- Konfigurasi `FAKEPAY_WEBHOOK_SECRET` (wajib, ≥ 32 byte) dan siklus hidup job (berhenti saat graceful shutdown).

## Komponen yang berubah
| Komponen | Perubahan | Risiko |
|---|---|---|
| `migrations/0004_payment.sql` | Tabel `payments` (partial unique: satu `PENDING`/`PAID` per order), `webhook_events` (PK `event_id`) | Sedang |
| `internal/stock` | Baru: kunci stok berurutan + operasi reserve/release/sell | **Tinggi**: dipakai checkout yang sudah berjalan |
| `internal/order` | Checkout memakai `internal/stock` (perilaku sama, test 002 tetap hijau) | Sedang |
| `internal/payment` | Mulai bayar, verifikasi tanda tangan, pemrosesan webhook, job kedaluwarsa + pembersihan idempotency | **Tinggi**: uang, endpoint dari pihak luar, konkurensi |
| `internal/platform/apperr` | `ORDER_NOT_PAYABLE`, `PAYMENT_IN_PROGRESS` (409), `INVALID_SIGNATURE` (401) | Rendah |
| `internal/platform/config`, `cmd/api` | Rahasia webhook, rute, start/stop job | Sedang |
| `loadtest/webhook.js` | AC-003-14 | Rendah |

## Alur data
- **Mulai bayar:** `POST /v1/orders/{id}/payments` (token keranjang, `Idempotency-Key`) → verifikasi token order (seperti `GET /v1/orders`) → transaksi: klaim key di `idempotency_keys` (cakupan keranjang order; hash memuat operasi `payment` sehingga key checkout tidak bisa dipakai ulang tanpa terdeteksi) → kunci order `FOR NO KEY UPDATE` (kompatibel dengan kunci FK dari INSERT `payments`; pelajaran T3 fitur 002) → cek `PENDING_PAYMENT` dan `expires_at > now()` → cek tidak ada pembayaran aktif → INSERT `payments` (`provider_ref` = `fp_` + 128-bit acak) → simpan respons.
- **Webhook:** `POST /v1/webhooks/fakepay` → body ≤ 16 KB → verifikasi `X-Fakepay-Timestamp` (±5 menit) dan `X-Fakepay-Signature` = hex(HMAC-SHA256(rahasia, `timestamp + "." + body`)) waktu-konstan → **401 tanpa menyentuh DB bila gagal** → parse → transaksi (lihat LLD).
- **Job:** ticker 30 s dalam proses; batch 100 order kedaluwarsa per transaksi dengan `FOR UPDATE SKIP LOCKED`; lalu hapus `idempotency_keys` > 24 jam (batch 1.000).

## Kontrak (link ke contracts/)
`contracts/payment.yaml` (OpenAPI 3.1): `POST /v1/orders/{id}/payments`, `POST /v1/webhooks/fakepay`. Divalidasi otomatis oleh `specs/contracts_test.go`.

## Alternatif yang dipertimbangkan & alasan memilih
| Alternatif | Keputusan |
|---|---|
| Job kedaluwarsa sebagai cron/worker terpisah atau antrean tertunda | Ditolak untuk sekarang, lihat ADR 0003 |
| Kunci pembayaran dulu lalu order (urutan alami webhook) | Ditolak: job mengunci order dulu; urutan berbeda antarjalur = deadlock. Webhook membaca `order_id` tanpa kunci, lalu mengunci order → pembayaran |
| Simpan semua webhook, termasuk yang tanda tangannya gagal | Ditolak: penyerang bisa membanjiri tabel. Yang gagal hanya dicatat di log (dengan rate per menit di metrik) |
| Tabel idempotency terpisah untuk pembayaran | Ditolak (KISS): `idempotency_keys` dipakai ulang; operasi masuk ke hash |
| Outbox untuk event `order.paid` | Ditunda (YAGNI): belum ada konsumen event |

## Rencana test (per jenis, lihat 7.2; sebut AC/TC yang diuji; link test-cases.md)
| Jenis | Cakupan | AC |
|---|---|---|
| Unit | Tanda tangan (benar, salah, rahasia lain, kosong, hex rusak), jendela waktu (batas ±5 menit), parse body, provider_ref acak | 003-3 |
| Integration (PostgreSQL, parameter runtime produksi) | Mulai bayar + idempotency; webhook PAID/FAILED/mismatch/telat/tidak dikenal; job kedaluwarsa; pembersihan idempotency | 003-1..10, -13 |
| Konkurensi | Webhook duplikat bersamaan; webhook PAID bersamaan dengan job; dua job bersamaan; mulai bayar bersamaan | 003-7, -11, -2 |
| Regresi | Seluruh test fitur 002 tetap hijau setelah refactor `internal/stock` | — |
| Keamanan | Pemindai log: tidak ada rahasia, tanda tangan, body mentah | 003-12 |
| Contract | Respons vs `payment.yaml` | 003-1, -2, -3 |
| Load | k6 webhook 50/detik (tanda tangan dihitung di k6); test integrasi waktu job untuk 1.000 order | 003-14 |

## Efisiensi & anggaran sumber daya (1.2; wajib bila menyentuh service, DB, atau data besar)
| Aspek | Keputusan |
|---|---|
| Volume & pertumbuhan data/trafik | 50.000 order/bulan → ±60.000 pembayaran, ±120.000 webhook/bulan; webhook dihapus setelah 1 tahun (job retensi terpisah) |
| Query baru + index (EXPLAIN untuk tabel besar) | `payments` UNIQUE `provider_ref`, partial UNIQUE `(order_id) WHERE status IN ('PENDING','PAID')`; `orders` index parsial `(expires_at) WHERE status = 'PENDING_PAYMENT'` untuk job; `idempotency_keys` index `(created_at)` untuk pembersihan. `EXPLAIN` query job di PR |
| Pool DB & timeout (acquire/query) | Pool tetap 10; job memakai 1 koneksi per batch; `lock_timeout` 500 ms di transaksi webhook/mulai bayar; job memakai `SKIP LOCKED` sehingga tidak menunggu kunci |
| Panggilan keluar: timeout, retry, circuit breaker | Tidak ada (penyedia disimulasikan) |
| Cache | Tidak ada |
| Memori: streaming/paginasi, struktur berbatas | Body webhook ≤ 16 KB; batch job 100 order |
| Async/antrean: idempotensi, DLQ, konkurensi | Webhook idempoten per `event_id`; job idempoten (status dicek di bawah kunci); satu goroutine job per instance |

## Dampak operasional (monitoring, alert, feature flag, rollout, rollback/kill switch)
- Metrik: `webhook_result_total{result}` (processed, duplicate, invalid_signature, unknown_reference, mismatch, paid_late, ignored), `payment_start_total{result}`, `order_expired_total`, `expiry_job_duration_seconds`.
- Log per webhook: `event_id`, hasil, alasan; tanpa body/tanda tangan/rahasia.
- Kill switch job: env `EXPIRY_JOB_ENABLED` (default true) bila job bermasalah; webhook tetap jalan.
- Runbook: rotasi rahasia webhook, menangani `PAID_LATE`/`MISMATCH` (refund manual), arti metrik.
- Rollback: revert PR; migrasi 0004 aditif.

<!-- Wajib untuk tingkat Besar -->
## Desain detail (LLD)

### Webhook `PAID`
```mermaid
sequenceDiagram
  participant P as fakepay
  participant H as payment.Handler
  participant DB as PostgreSQL
  P->>H: POST /v1/webhooks/fakepay (X-Fakepay-Timestamp, X-Fakepay-Signature, body)
  H->>H: body ≤ 16 KB; |now − ts| ≤ 5 m; HMAC waktu-konstan
  alt tanda tangan/waktu gagal
    H-->>P: 401 INVALID_SIGNATURE (log saja, DB tidak disentuh)
  else valid
    H->>DB: BEGIN; SET LOCAL lock_timeout = '500ms'
    H->>DB: INSERT webhook_events (event_id) ON CONFLICT DO NOTHING
    alt event sudah ada
      H-->>P: 200 (duplicate)
    else baru
      H->>DB: SELECT id, order_id FROM payments WHERE provider_ref = $1 (tanpa kunci)
      alt tidak dikenal
        H->>DB: UPDATE webhook_events result = UNKNOWN_REFERENCE; COMMIT
      else dikenal
        H->>DB: SELECT order … FOR NO KEY UPDATE → SELECT payment … FOR UPDATE
        alt webhook PAID dan payment EXPIRED (order sudah dikedaluwarsakan job)
          H->>DB: payment PAID_LATE (refund manual, G1)
        else payment final lainnya
          H->>DB: result = IGNORED
        else status FAILED
          H->>DB: payment FAILED
        else jumlah/mata uang beda
          H->>DB: payment MISMATCH
        else order EXPIRED
          H->>DB: payment PAID_LATE
        else
          H->>DB: stock.LockOrdered(product order) → Sell (on_hand −= qty, reserved −= qty)
          H->>DB: order PAID; riwayat PENDING_PAYMENT → PAID ('payment'); payment PAID
        end
        H->>DB: COMMIT
      end
      H-->>P: 200
    end
  end
```

### Job kedaluwarsa (per batch)
```sql
-- 1 transaksi per batch; SKIP LOCKED: order yang sedang diproses webhook/instance lain dilewati, diambil batch berikutnya
SELECT id FROM orders WHERE status = 'PENDING_PAYMENT' AND expires_at < now()
ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED;
-- lalu: kunci pembayaran PENDING milik order tsb → EXPIRED; jumlahkan kuantitas per produk;
-- stock.LockOrdered → Release (reserved −= qty); order → EXPIRED; riwayat ('expired')
```

### Urutan kunci (semua jalur)
`orders` → `payments` → `stock` (urut `product_id`). Checkout (002) tidak mengunci order yang sudah ada (ia membuat order baru) sehingga tidak bertabrakan dengan urutan ini.

### Model data & migrasi
```sql
payments(id uuid PK, order_id uuid FK→orders, provider_ref text UNIQUE, amount bigint CHECK ≥ 0, currency char(3) CHECK = 'IDR',
         status text CHECK IN ('PENDING','PAID','FAILED','EXPIRED','MISMATCH','PAID_LATE'), created_at, updated_at)
  + UNIQUE (order_id) WHERE status IN ('PENDING','PAID')
webhook_events(event_id text PK CHECK 1..100 karakter, provider_ref text, event_status text, result text, reason text, received_at)
orders: + index parsial (expires_at) WHERE status = 'PENDING_PAYMENT'
idempotency_keys: + index (created_at)
```

### State machine
| Entitas | Dari | Ke | Pemicu |
|---|---|---|---|
| Order | `PENDING_PAYMENT` | `PAID` | Webhook PAID valid, jumlah cocok, order belum `EXPIRED` (status; order yang lewat `expires_at` tetapi belum disentuh job tetap diterima — keputusan PO 2026-12-04 di sesi, review security T3) |
| Order | `PENDING_PAYMENT` | `EXPIRED` | Job |
| Payment | — | `PENDING` | Mulai bayar |
| Payment | `PENDING` | `PAID` / `FAILED` / `MISMATCH` / `PAID_LATE` | Webhook |
| Payment | `PENDING` | `EXPIRED` | Job (order kedaluwarsa) |
| Payment | `EXPIRED` | `PAID_LATE` | Webhook PAID terlambat |
Semua status selain `PENDING` final untuk pembayaran, dengan satu pengecualian: webhook `PAID` untuk pembayaran `EXPIRED` (urutan job lalu webhook terlambat) → `PAID_LATE`, karena uang pelanggan sudah diterima. Webhook lain untuk pembayaran final dicatat `IGNORED`.

### Kontrak error
| Kode | HTTP | Kapan | Aman diulang? |
|---|---|---|---|
| `ORDER_NOT_FOUND` | 404 | Token salah / order tidak ada | Tidak |
| `ORDER_NOT_PAYABLE` | 409 | Order bukan `PENDING_PAYMENT` atau sudah kedaluwarsa | Tidak |
| `PAYMENT_IN_PROGRESS` | 409 | Sudah ada pembayaran `PENDING`/`PAID` | Tidak (tunggu hasil) |
| `INVALID_SIGNATURE` | 401 | Tanda tangan/timestamp webhook tidak valid | Ya, dengan tanda tangan benar |
| `UNAVAILABLE` | 503 | `lock_timeout`/timeout | Ya |

## Threat model (STRIDE ringkas)
| Aset/alur | Ancaman | Mitigasi | Test/verifikasi |
|---|---|---|---|
| Webhook | **S**: webhook palsu menandai order PAID | HMAC-SHA256 dengan rahasia ≥ 32 byte dari env; banding waktu-konstan; 401 tanpa menyentuh DB | AC-003-3, unit tanda tangan |
| Webhook | **S/R**: replay webhook lama | Jendela waktu ±5 menit; dedup `event_id` | AC-003-3, -7 |
| Jumlah pembayaran | **T**: membayar lebih sedikit | Jumlah & mata uang dicocokkan dengan pembayaran; beda → `MISMATCH`, order tidak PAID | AC-003-5 |
| Stok | **T/D**: double-sell atau rilis ganda; deadlock antarjalur | Urutan kunci order → pembayaran → stok; status dicek di bawah kunci; `SKIP LOCKED` di job | AC-003-7, -11 |
| Keberadaan pembayaran | **I**: menebak `provider_ref` lewat kode status | `provider_ref` tidak dikenal → 200 (sama dengan diproses); ref 128-bit acak | AC-003-9 |
| Rahasia webhook | **I**: bocor lewat log/repo | Env saja, divalidasi panjangnya saat startup, tidak pernah di log/respons; repo publik tanpa rahasia | AC-003-12, pemindai log |
| Endpoint webhook | **D**: banjir request bertanda tangan salah | Body ≤ 16 KB; verifikasi sebelum DB; yang gagal tidak disimpan; metrik `invalid_signature`; rate limit **belum** (risiko diterima, sama dengan 002) | Unit batas body |
| Pembayaran telat | **T**: order hidup lagi setelah stok dijual | Order `EXPIRED` final; `PAID_LATE` + refund manual (G1) | AC-003-8 |
| Hak akses | **E**: webhook memakai token keranjang | Webhook tidak menerima token keranjang; mulai bayar butuh token order | AC-003-2 |

## Klasifikasi data
| Data | Kategori | Disimpan di | Log/telemetri? | Retensi |
|---|---|---|---|---|
| `FAKEPAY_WEBHOOK_SECRET` | Rahasia | Env saja | Tidak | Rotasi lewat runbook |
| `provider_ref`, jumlah, status pembayaran | Internal | `payments` | Ya (`payment_id`, hasil) | Mengikuti order |
| Event webhook | Internal, audit | `webhook_events` (tanpa body mentah) | Ya (`event_id`, hasil, alasan) | 1 tahun |
| Tanda tangan, body webhook mentah | Rahasia sementara | Tidak disimpan | Tidak | — |

## Keputusan yang diminta dari tech lead
1. ADR 0003 (job dalam proses dengan `SKIP LOCKED`).
2. Refactor `internal/stock` sebagai bagian fitur ini (menyentuh checkout 002 yang sudah berjalan, dilindungi test 002).
3. Urutan kunci order → pembayaran → stok di semua jalur.
4. Risiko diterima: tanpa rate limit webhook (seperti 002).
