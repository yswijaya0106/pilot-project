# 0003 — Job kedaluwarsa order berjalan dalam proses layanan dengan `FOR UPDATE SKIP LOCKED`
Status: Diterima · Tanggal: 2026-12-04 · Pemutus: tech lead (PO pada profil Minimal)

## Konteks
Order `PENDING_PAYMENT` yang lewat 15 menit harus kedaluwarsa dan stoknya dilepas (spec 003, BR-4, REQ-003-6), aman bila beberapa instance berjalan, dan tidak boleh bertabrakan dengan webhook `PAID` yang datang bersamaan (AC-003-11). Belum ada scheduler, antrean, atau orkestrator di pilot (ADR 0001: satu layanan, satu PostgreSQL).

## Keputusan
Goroutine dalam setiap instance layanan menjalankan job tiap 30 detik. Setiap batch (≤ 100 order) satu transaksi: `SELECT … WHERE status = 'PENDING_PAYMENT' AND expires_at < now() ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED`, lalu pembayaran → stok (berurutan, ADR 0002) dengan urutan kunci yang sama dengan webhook. Order yang sedang dikunci webhook atau instance lain dilewati dan diambil di putaran berikutnya. Job berhenti saat graceful shutdown dan bisa dimatikan dengan `EXPIRY_JOB_ENABLED=false`.

## Alternatif yang ditolak
- Cron/worker terpisah — menambah artefak deploy dan konfigurasi untuk satu query berkala; manfaat isolasi belum dibutuhkan pada skala pilot.
- Antrean pesan tertunda (delay 15 menit per order) — butuh broker (ditolak di ADR 0001) dan tetap butuh pemeriksaan status di bawah kunci.
- Kedaluwarsa "malas" saat order dibaca/dibayar — stok tetap tertahan untuk order yang tidak pernah disentuh lagi (melanggar BR-4).
- Advisory lock global agar hanya satu instance menjalankan job — mencegah paralelisme dan menambah titik gagal; `SKIP LOCKED` sudah membagi kerja dengan aman.

## Konsekuensi
- Positif: tanpa komponen baru; aman multi-instance; tidak menunggu kunci (tidak menambah antrean di pool).
- Negatif/utang: stok dilepas sampai 30 detik setelah `expires_at`; setiap instance mengirim query tiap 30 detik (murah dengan index parsial).
- Yang harus dipantau: `expiry_job_duration_seconds`, jumlah order `PENDING_PAYMENT` yang lewat `expires_at` > 1 menit (harus 0).
