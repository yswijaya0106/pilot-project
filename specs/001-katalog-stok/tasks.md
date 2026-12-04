# Tasks 001 — Katalog & stok

Setiap tugas = satu branch = satu PR ke `main` (tanpa PR bertumpuk; lihat friksi F10). Di dalam setiap PR, commit test (merah) mendahului commit implementasi (hijau), sehingga urutan test-first terlihat di riwayat.

| ID | Tugas | AC / TC | Bergantung pada | File/modul | Mode (4.5) | Status |
|----|-------|---------|-----------------|------------|------------|--------|
| T1 | Walking skeleton: `go.mod`, `Makefile`, `.golangci.yml`, `.env.example`, `Dockerfile`, config, logging, `cmd/api` dengan `/healthz` dan graceful shutdown | AC-001-11 / TC-001-16 | — | cmd/api, internal/platform/{config,logging} | Interaktif | selesai |
| T2 | Middleware HTTP: trace (`traceparent`), access log, recover, timeout; `apperr`; helper JSON; metrik Prometheus | AC-001-10 / TC-001-14, -15, -19 | T1 | internal/platform/{httpx,apperr} | Interaktif | selesai |
| T3 | Platform DB: `pgxpool` + timeout, runner migrasi `embed`, `migrations/0001_catalog.sql`, `/readyz` | AC-001-7 (constraint), AC-001-11 / TC-001-11 (DB), -17 | T1 | internal/platform/db, migrations | Interaktif | selesai |
| T4 | Modul catalog: cursor, repository (1 query), handler daftar & detail, contract test, `EXPLAIN ANALYZE` di PR | AC-001-1..8 / TC-001-1..12, -18 | T2, T3 | internal/catalog | Interaktif (Opus untuk review) | selesai |
| T5 | Load test k6 + workflow terjadwal/manual; runbook (jalankan lokal, arti `/readyz` 503, skenario UAT HTTP) | AC-001-9 / TC-001-13 | T4 | loadtest/, .github/workflows/load.yml, docs/runbook | Interaktif | selesai |

Tidak ada tugas yang memenuhi syarat mode latar belakang (4.5 mensyaratkan tingkat Kecil); kandidat pertama muncul sebagai perbaikan kecil setelah fitur 001.

Perkiraan ukuran PR: T1 ±300 baris, T2 ±350, T3 ±250, T4 ±500 (justifikasi: test integrasi + contract test), T5 ±150.
