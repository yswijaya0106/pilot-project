# 0001 — Monolit modular Go + PostgreSQL untuk pilot-order
Status: Diusulkan · Tanggal: 2026-12-04 · Pemutus: pemilik repo (tech lead/PO)

## Konteks
Pilot dipakai untuk mengukur penerapan standar v1.14 (rollout tahap 1, standar 9.1). Domain pemesanan & pembayaran
memerlukan transaksi konsisten (stok, order, pembayaran), idempotensi, dan event. Tim: satu developer dibantu agen.
Requirement terkait: BR-1 sampai BR-6 di docs/kickoff.md.

## Keputusan
Satu layanan Go (net/http standard library) dengan modul per domain di `internal/`, satu database PostgreSQL,
dan outbox table untuk event; tanpa message broker dan tanpa microservice.

## Alternatif yang ditolak
- Microservice per domain (catalog, order, payment) — tidak ada kebutuhan skala atau tim terpisah (standar 1.2, YAGNI); menambah transaksi terdistribusi.
- Framework web (Gin/Echo) — net/http Go modern sudah cukup untuk routing berpola; satu dependency lebih sedikit.
- ORM — query SQL eksplisit dengan pgx lebih mudah di-`EXPLAIN` dan direview untuk N+1.

## Konsekuensi
- Positif: transaksi lokal untuk stok + order + outbox; satu pipeline; mudah dijalankan agen dan CI.
- Negatif/utang: batas modul ditegakkan lewat aturan import dan review, bukan lewat proses terpisah.
- Yang harus dipantau: ukuran pool DB vs `max_connections`, waktu test suite (≤ 15 menit), kopling antarmodul.
