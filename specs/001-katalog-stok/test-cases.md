# Test cases 001 — Katalog & stok
Disetujui QA (profil Minimal: PO): PO, 2026-12-04 (G2) · Sinkron ke: tidak ada

Disusun dari spec 001 (11 AC) dengan partisi ekuivalen, nilai batas, dan error guessing (standar 7.4). Semua data dari fixture sintetis `catalog_fixture` (produk `P-001`…`P-025` aktif, `P-900` nonaktif).

| TC | AC | Judul | Jenis | Prioritas | Prasyarat & data | Langkah | Hasil diharapkan | Eksekusi | Alasan kelas | Script / lokasi | Status |
|----|----|-------|-------|-----------|------------------|---------|------------------|----------|--------------|-----------------|--------|
| TC-001-1 | AC-001-1 | Halaman pertama berukuran 10 | Positif | Tinggi | 25 produk aktif dengan `created_at` berbeda | `GET /v1/products?limit=10` | 200; 10 item terurut `created_at` turun lalu `id` turun; `next_cursor` tidak kosong | Auto-API | Butuh DB nyata untuk urutan | internal/catalog/catalog_integration_test.go | dieksekusi-lulus |
| TC-001-2 | AC-001-2 | Paginasi stabil walau ada insert di tengah | State | Tinggi | 25 produk aktif | Ambil halaman 1 (limit 10); sisipkan produk baru; ambil halaman 2 dan 3 dengan cursor | Gabungan 3 halaman = 25 produk awal, tanpa duplikat/terlewat; halaman 3 berisi 5 item dan `next_cursor` = `null`; produk baru tidak muncul di halaman 2–3 | Auto-API | Perilaku bergantung pada query DB | internal/catalog/catalog_integration_test.go | dieksekusi-lulus |
| TC-001-3 | AC-001-3 | `limit` di bawah batas | Batas | Tinggi | — | `limit=0`, `limit=-1`, `limit=abc` | 400; `error.code` = `VALIDATION_ERROR` | Auto-Unit | Validasi tanpa DB | internal/catalog/handler_test.go | dieksekusi-lulus |
| TC-001-4 | AC-001-3 | `limit` di batas dan di atas batas | Batas | Tinggi | Repository palsu | `limit=1`, `limit=100`, `limit=101` | 1 dan 100: lolos validasi; 101: 400 `VALIDATION_ERROR` | Auto-Unit | Validasi tanpa DB | internal/catalog/handler_test.go | dieksekusi-lulus |
| TC-001-5 | AC-001-3 | Cursor tidak valid | Negatif | Tinggi | — | `cursor` bukan base64, base64 berisi JSON rusak, cursor > 200 karakter | 400 `VALIDATION_ERROR`; tidak ada query ke DB | Auto-Unit | Decode cursor murni | internal/catalog/cursor_test.go | dieksekusi-lulus |
| TC-001-6 | AC-001-3 | Tanpa `limit` memakai default 20 | Positif | Sedang | 25 produk aktif | `GET /v1/products` | 200; 20 item; `next_cursor` tidak kosong | Auto-API | Butuh DB untuk jumlah item | internal/catalog/catalog_integration_test.go | dieksekusi-lulus |
| TC-001-7 | AC-001-4 | Produk nonaktif tidak tampil | Negatif | Tinggi | 25 aktif + `P-900` nonaktif dengan `created_at` terbaru | Ambil semua halaman | `P-900` tidak muncul di halaman mana pun | Auto-API | Filter di query | internal/catalog/catalog_integration_test.go | dieksekusi-lulus |
| TC-001-8 | AC-001-5 | Detail produk sesuai kontrak | Positif | Tinggi | `P-001` aktif, harga 150000, `on_hand` 5, `reserved` 2 | `GET /v1/products/{id P-001}` | 200; field sesuai `contracts/catalog.yaml` (divalidasi kin-openapi); `price` = `{150000, "IDR"}`; `available_stock` = 3 | Auto-API | Contract test butuh respons nyata | internal/catalog/contract_test.go | dieksekusi-lulus |
| TC-001-9 | AC-001-6 | Detail produk tidak ada atau nonaktif | Negatif | Tinggi | UUID acak yang tidak ada; `P-900` | `GET /v1/products/{id}` untuk keduanya | 404; `error.code` = `PRODUCT_NOT_FOUND`; pesan tidak membedakan "tidak ada" dan "nonaktif" | Auto-API | Butuh DB | internal/catalog/catalog_integration_test.go | dieksekusi-lulus |
| TC-001-10 | AC-001-6 | ID bukan UUID | Negatif | Sedang | — | `GET /v1/products/abc`, `/v1/products/123` | 400 `VALIDATION_ERROR`; tidak ada query ke DB | Auto-Unit | Validasi path murni | internal/catalog/handler_test.go | dieksekusi-lulus |
| TC-001-11 | AC-001-7 | Perhitungan stok tersedia | Batas | Tinggi | — | (on_hand, reserved) = (5,2), (2,2), (0,0); insert `reserved` > `on_hand` ke DB | 3, 0, 0; insert ditolak oleh check constraint | Auto-Unit + Auto-API | Rumus murni; constraint butuh DB | internal/catalog/stock_test.go, migrations test | dieksekusi-lulus |
| TC-001-12 | AC-001-8 | Jumlah query per request | Non-fungsional | Tinggi | 120 produk aktif; tracer penghitung query pgx | `GET /v1/products?limit=100` dan `GET /v1/products/{id}` | Masing-masing ≤ 2 query (target: 1) | Auto-API | Butuh pool nyata dengan tracer | internal/catalog/catalog_integration_test.go | dieksekusi-lulus |
| TC-001-13 | AC-001-9 | Latency di bawah beban | Non-fungsional | Tinggi | 1.000 produk; layanan + PostgreSQL di runner CI | k6: 200 rps × 60 s, campuran daftar (70%) dan detail (30%) | `p(95)` < 200 ms; `http_req_failed` = 0 | Auto-API | Skrip k6 terjadwal/manual, bukan per PR | loadtest/catalog.js | dieksekusi-lulus |
| TC-001-14 | AC-001-10 | Satu access log per request | Positif | Tinggi | Handler uji; logger ke buffer | 1 request sukses, 1 request 404 | Tepat 1 baris JSON per request berisi `trace_id`, `http.method`, `http.route` (template), `http.status_code`, `duration_ms` | Auto-Unit | Middleware dengan httptest | internal/platform/httpx/middleware_test.go | dieksekusi-lulus |
| TC-001-15 | AC-001-10 | Propagasi `traceparent` | State | Sedang | — | Header `traceparent` valid; header rusak; tanpa header | Valid: `trace_id` sama dengan header; rusak/tanpa: `trace_id` baru 32 hex | Auto-Unit | Parsing murni | internal/platform/httpx/trace_test.go | dieksekusi-lulus |
| TC-001-16 | AC-001-11 | Liveness | Positif | Sedang | Layanan berjalan | `GET /healthz` | 200 | Auto-Unit | Tanpa dependensi | cmd/api/main_test.go | dieksekusi-lulus |
| TC-001-17 | AC-001-11 | Readiness saat DB mati dan pulih | State | Tinggi | Pool ke PostgreSQL test | `GET /readyz`; hentikan akses DB (pool ditutup/arah ke port mati); `GET /readyz`; pulihkan; `GET /readyz` | 200 → 503 → 200 | Auto-API | Butuh DB nyata | internal/platform/db/ready_test.go | dieksekusi-lulus |
| TC-001-18 | AC-001-3, AC-001-6 | Input berbahaya | Negatif | Tinggi | — | `cursor` dan `id` berisi `' OR 1=1 --` dan karakter kontrol | 400 `VALIDATION_ERROR`; tidak ada 500; tidak ada SQL dinamis | Auto-Unit | Validasi murni | internal/catalog/handler_test.go | dieksekusi-lulus |
| TC-001-19 | AC-001-10 | Panic di handler | Negatif | Sedang | Handler yang panic | 1 request | 500 `INTERNAL`; tepat 1 log `ERROR` berisi stack; proses tetap hidup | Auto-Unit | Middleware recover | internal/platform/httpx/middleware_test.go | dieksekusi-lulus |

Jenis: Positif | Negatif | Batas | State | Non-fungsional | Regresi | UX
Eksekusi: Auto-Unit | Auto-API | Auto-E2E | Manual | Kandidat-Auto
Status: draft | disetujui | otomatis | dieksekusi-lulus | dieksekusi-gagal

## Ringkasan
- 19 TC: Auto-Unit 9, Auto-API 9, Auto-Unit + Auto-API 1, Auto-E2E 0, Manual 0.
- Setiap AC punya ≥ 1 TC; AC dengan input/aturan punya TC negatif (AC-001-3, -4, -6, -10).
- Tidak ada E2E UI (backend saja); UAT ringan PO lewat skenario HTTP di `docs/runbook/`.
