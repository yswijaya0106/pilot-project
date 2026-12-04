# Tasks 002 — Keranjang & checkout

Satu tugas = satu branch = satu PR ke `main`, dimulai dari `main` setelah PR sebelumnya di-merge (CLAUDE.md, F10). Di setiap PR, commit test merah mendahului implementasi. Review keamanan profil Penuh: subagent `security` untuk T3 dan T4.

| ID | Tugas | AC / TC | Bergantung pada | File/modul | Mode (4.5) | Status |
|----|-------|---------|-----------------|------------|------------|--------|
| T1 | Migrasi 0002 (tabel, constraint, trigger append-only), kode error baru di `apperr`, batas body 16 KB, helper token Bearer | AC-002-13 (trigger) / TC-002-26, -31, -4 | — | migrations, internal/platform/{apperr,httpx} | Interaktif | selesai |
| T2 | Modul cart: token, repository, `POST /v1/carts`, `GET /v1/carts/{id}`, `PUT …/items/{product_id}` | AC-002-1..5 / TC-002-1..10 | T1 | internal/cart | Interaktif | selesai |
| T3 | Checkout: validasi pelanggan, idempotency, service transaksi (ADR 0002), `POST /v1/carts/{id}/checkout` | AC-002-6..11, -13 / TC-002-11..23, -25 | T2 | internal/order | Interaktif (Opus; review `security`) | selesai |
| T4 | `GET /v1/orders/{id}`, pemindai log data pribadi, contract test 002 | AC-002-12, -14 / TC-002-24, -27..29 | T3 | internal/order | Interaktif (review `security`) | selesai |
| T5 | Load test checkout k6 + workflow; runbook (alur checkout, skenario UAT, penanganan `OUT_OF_STOCK`/`REQUEST_IN_PROGRESS`) | AC-002-15 / TC-002-30 | T4 | loadtest, docs/runbook | Interaktif | selesai |

Tidak ada tugas yang memenuhi syarat mode latar belakang (4.5: hanya tingkat Kecil).

Perkiraan ukuran PR: T1 ±250, T2 ±550, T3 ±800 (justifikasi: test konkurensi + decision table idempotency), T4 ±400, T5 ±200.
