# Tasks 003 — Pembayaran dan kedaluwarsa order

Satu tugas = satu branch = satu PR ke `main` (standar v1.17, 6.1: tanpa PR bertumpuk; branch lokal boleh berantai). Commit test merah mendahului implementasi. **Review subagent wajib** (tingkat Besar, v1.17 G6): `security` untuk T2–T4, `reviewer` untuk T1; setiap temuan diperbaiki dengan test reproduksi lebih dulu. Keputusan ditanyakan di sesi (v1.17, 3).

| ID | Tugas | AC / TC | Bergantung pada | File/modul | Mode (4.5) | Status |
|----|-------|---------|-----------------|------------|------------|--------|
| T1 | `internal/stock` (kunci berurutan, reserve/release/sell) + checkout memakai helper ini; migrasi 0004; kode error; konfigurasi rahasia webhook (dibaca, panjang minimal, disensor di log; kewajiban saat startup ditunda ke T3, review T1) | TC-003-25 | — | internal/stock, internal/order, migrations, platform | Interaktif (review `reviewer`) | selesai |
| T2 | Mulai pembayaran `POST /v1/orders/{id}/payments` | AC-003-1, -2 / TC-003-1..5 | T1 | internal/payment | Interaktif (review `security`) | selesai |
| T3 | Webhook: verifikasi tanda tangan & waktu, dedup event, transisi PAID/FAILED/MISMATCH/PAID_LATE/IGNORED/UNKNOWN, log bersih; rahasia webhook wajib saat startup | AC-003-3..9, -12 / TC-003-6..15, -19, -23, -26 | T2 | internal/payment | Interaktif (Opus; review `security`) | selesai |
| T4 | Job kedaluwarsa + pembersihan idempotency + siklus hidup di `cmd/api` + kill switch | AC-003-10, -11, -13 / TC-003-16..18, -20 | T3 | internal/payment, cmd/api | Interaktif (Opus; review `security`) | selesai |
| T5 | Load test webhook (k6 menghitung HMAC) + test kinerja job 1.000 order + contract test + runbook (rotasi rahasia, PAID_LATE/MISMATCH) | AC-003-14 / TC-003-21, -22, -24 | T4 | loadtest, internal/payment, docs/runbook | Interaktif | selesai |

Tidak ada tugas tingkat Kecil, jadi tidak ada mode latar belakang (4.5).

Perkiraan ukuran PR: T1 ±450 (refactor + migrasi), T2 ±500, T3 ±900 (decision table + konkurensi), T4 ±600, T5 ±300.

## Catatan dari review security T2 (untuk T3/T4)
- Mulai bayar mengklaim `idempotency_keys` (KEY SHARE pada `carts`) sebelum mengunci order. Pembersihan idempotency di T4 harus berjalan di transaksi terpisah dari batch kedaluwarsa yang memegang `orders FOR UPDATE`.
- Replay dengan key lama setelah pembayaran FAILED/EXPIRED mengembalikan 201 berisi body PENDING lama (semantik idempotency). Bayar ulang wajib memakai key baru (TC-003-11); dicatat di runbook T5.

## Catatan dari review security T4
- Risiko diterima (SARAN 1): klien me-retry key > 24 jam tepat saat pembersihan menghapusnya → `Claim` bisa mendapat `ErrNoRows` → satu respons 500 (tanpa kerusakan data; jendela sangat sempit; retry key > 24 jam di luar pola klien). Ditinjau ulang bila muncul di log.
- Untuk runbook T5 (SARAN 4): `EXPIRY_JOB_ENABLED=false` mematikan kedaluwarsa order **dan** retensi idempotency 24 jam (REQ-003-8); saat kill switch aktif, stok order kedaluwarsa tetap terpesan dan tabel `idempotency_keys` tumbuh.
- Runbook T5: arti `expiry_job_skipped_total{reason}` (`stock_busy` normal saat ramai; `stock_inconsistent` perlu koreksi stok oleh ops, `order_id` ada di log `expiry job skipped orders`).
