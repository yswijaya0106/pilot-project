# Spec 003 — Pembayaran (webhook simulasi) dan kedaluwarsa order

## Tujuan & alasan bisnis
Order yang dibuat di checkout (fitur 002) dibayar lewat penyedia pembayaran, dan status order mengikuti hasil pembayaran yang **terverifikasi**. Order yang tidak dibayar dalam 15 menit kedaluwarsa dan stoknya dikembalikan, sehingga stok tidak tertahan selamanya.
Metrik keberhasilan: 0 order berstatus PAID tanpa webhook bertanda tangan valid; 0 stok tertahan pada order kedaluwarsa > 1 menit setelah `expires_at`; webhook duplikat tidak pernah memproses dua kali.
Sumber: docs/kickoff.md BR-3, BR-4, BR-7 · constitution 11 · ADR 0002 (catatan implementasi: semua penulis stok mengunci berurutan)

Tingkat: **Besar** — pembayaran, endpoint publik yang menerima panggilan dari pihak luar (webhook), perubahan stok lintas modul. G5 dan review profil Penuh; review subagent wajib (standar v1.17, G6).

Penyedia pembayaran disimulasikan (`fakepay`, asumsi S3 kickoff): layanan membuat "intent" pembayaran secara lokal dan menerima webhook bertanda tangan HMAC-SHA256 dengan rahasia bersama. Tidak ada panggilan jaringan ke luar.

## User story
- Sebagai pelanggan, saya ingin memulai pembayaran untuk order saya dan mendapat referensi pembayaran, agar bisa membayar di penyedia.
- Sebagai sistem, saya ingin status order berubah menjadi PAID hanya ketika penyedia mengirim notifikasi yang terbukti asli, agar tidak ada order "lunas" palsu.
- Sebagai pemilik toko, saya ingin stok order yang tidak dibayar kembali tersedia setelah 15 menit.
- Sebagai tim CS, saya ingin setiap perubahan status pembayaran dan order tercatat, agar sengketa pembayaran bisa ditelusuri.

## Requirement
- REQ-003-1 (BR-3): Pemegang token keranjang bisa memulai pembayaran untuk order `PENDING_PAYMENT` yang belum kedaluwarsa; hasilnya pembayaran berstatus `PENDING` dengan `provider_ref` unik, jumlah = total order, wajib `Idempotency-Key`. Satu order boleh punya beberapa percobaan, tetapi paling banyak satu yang `PENDING` atau `PAID`.
- REQ-003-2 (BR-3, constitution 11): Webhook `fakepay` diterima hanya bila tanda tangan HMAC-SHA256 atas `timestamp.body` valid dengan rahasia bersama dan `timestamp` tidak lebih dari 5 menit dari jam server; selain itu ditolak tanpa mengubah apa pun.
- REQ-003-3 (BR-3): Webhook `PAID` yang valid untuk pembayaran `PENDING` dengan jumlah dan mata uang yang cocok: pembayaran → `PAID`, order → `PAID`, stok terpesan berubah menjadi terjual (`on_hand` dan `reserved` sama-sama berkurang), semuanya dalam satu transaksi dengan kunci stok berurutan (ADR 0002).
- REQ-003-4 (BR-3): Webhook `FAILED` yang valid: pembayaran → `FAILED`; order tetap `PENDING_PAYMENT` dan pelanggan boleh memulai pembayaran baru selama belum kedaluwarsa.
- REQ-003-5 (BR-3): Webhook diproses tepat sekali per `event_id`: event yang sama dikirim ulang dijawab 200 tanpa efek ulang.
- REQ-003-6 (BR-4): Order `PENDING_PAYMENT` yang melewati `expires_at` diubah menjadi `EXPIRED` oleh job berkala, stok terpesannya dilepas (`reserved` berkurang), dan pembayaran `PENDING`-nya ditandai `EXPIRED`; aman dijalankan beberapa instance sekaligus.
- REQ-003-7 (BR-7): Setiap transisi status order dicatat di riwayat append-only (fitur 002); setiap webhook yang diterima (valid atau ditolak) tercatat dengan alasan, tanpa body mentah dan tanpa data pribadi.
- REQ-003-8 (spec 002 retensi): Respons idempotency yang lebih tua dari 24 jam dihapus oleh job yang sama.
- REQ-003-9 (constitution 4): Webhook p95 ≤ 200 ms pada 50 webhook/detik; job kedaluwarsa memproses ≥ 1.000 order dalam ≤ 5 detik.

## Acceptance criteria
- AC-003-1 (REQ-003-1): Given order `PENDING_PAYMENT` belum kedaluwarsa, When `POST /v1/orders/{id}/payments` dengan token dan key baru, Then 201 berisi `payment_id`, `provider_ref`, `status` = `PENDING`, `amount` = total order; diulang dengan key sama → respons identik.
- AC-003-2 (REQ-003-1): Given order bukan `PENDING_PAYMENT`, sudah kedaluwarsa, atau sudah punya pembayaran `PENDING`/`PAID`, Then 409 dengan kode `ORDER_NOT_PAYABLE` atau `PAYMENT_IN_PROGRESS`; tanpa token/token lain → 404 `ORDER_NOT_FOUND`.
- AC-003-3 (REQ-003-2): Given webhook dengan tanda tangan salah, tanpa tanda tangan, rahasia lain, atau `timestamp` lebih dari 5 menit lalu/ke depan, Then 401 `INVALID_SIGNATURE` dan tidak ada perubahan pada pembayaran, order, maupun stok.
- AC-003-4 (REQ-003-3): Given pembayaran `PENDING` untuk order berisi 2 × A, When webhook `PAID` valid dengan jumlah cocok, Then 200; pembayaran dan order `PAID`; `on_hand` A turun 2 dan `reserved` A turun 2; riwayat order bertambah `PENDING_PAYMENT → PAID` dengan alasan `payment`.
- AC-003-5 (REQ-003-3): Given webhook `PAID` dengan jumlah atau mata uang tidak cocok, Then 200 (agar penyedia berhenti mengirim ulang), pembayaran ditandai `MISMATCH`, order tetap `PENDING_PAYMENT`, stok tidak berubah, dan tercatat untuk tindak lanjut CS.
- AC-003-6 (REQ-003-4): Given pembayaran `PENDING`, When webhook `FAILED` valid, Then 200; pembayaran `FAILED`; order tetap `PENDING_PAYMENT`; pelanggan bisa memulai pembayaran baru (201).
- AC-003-7 (REQ-003-5): Given webhook valid yang sudah diproses, When event yang sama dikirim ulang (termasuk bersamaan), Then 200 dan efeknya terjadi tepat sekali (stok tidak dikurangi dua kali).
- AC-003-8 (REQ-003-3, REQ-003-6): Given order sudah `EXPIRED`, When webhook `PAID` valid datang terlambat, Then 200; pembayaran ditandai `PAID_LATE`, order tetap `EXPIRED`, stok tidak berubah, dan tercatat untuk pengembalian dana manual oleh CS.
- AC-003-9 (REQ-003-2): Given webhook valid untuk `provider_ref` yang tidak dikenal, Then 200 dan tercatat sebagai `UNKNOWN_REFERENCE` (tidak membocorkan keberadaan pembayaran lewat kode status).
- AC-003-10 (REQ-003-6): Given 3 order `PENDING_PAYMENT`, 2 di antaranya lewat `expires_at`, When job kedaluwarsa berjalan, Then tepat 2 order `EXPIRED`, `reserved` produknya berkurang sesuai kuantitas, riwayat bertambah `PENDING_PAYMENT → EXPIRED` dengan alasan `expired`, dan order ketiga tidak berubah.
- AC-003-11 (REQ-003-6): Given dua instance job berjalan bersamaan atas order kedaluwarsa yang sama, dan/atau webhook `PAID` tiba bersamaan dengan job, Then setiap order berakhir di tepat satu status akhir, `reserved` tidak pernah dilepas dua kali, dan tidak ada deadlock atau 5xx.
- AC-003-12 (REQ-003-7): Given webhook valid maupun ditolak, Then satu baris log terstruktur per webhook berisi `event_id`, hasil, dan alasan; tidak ada body mentah, tanda tangan, rahasia, atau data pribadi di log.
- AC-003-13 (REQ-003-8): Given respons idempotency berumur 25 jam dan 1 jam, When job berjalan, Then hanya yang 25 jam terhapus.
- AC-003-14 (REQ-003-9): Given 50 webhook valid/detik selama 60 detik di CI, Then p95 webhook ≤ 200 ms tanpa 5xx; Given 1.000 order kedaluwarsa, Then job selesai ≤ 5 detik.

## Data
- Data pribadi yang diproses: tidak ada data pribadi baru. Webhook hanya memuat `provider_ref`, jumlah, status, `event_id`.
- Rahasia: kunci HMAC `FAKEPAY_WEBHOOK_SECRET` dari environment; tidak pernah di log, respons, atau repo (repo publik).
- Retensi: catatan webhook 1 tahun; respons idempotency 24 jam.

## Non-functional requirements
- Latency: webhook p95 ≤ 200 ms; mulai pembayaran p95 ≤ 300 ms · Throughput: 50 webhook/detik
- Keamanan: banding tanda tangan waktu-konstan; jendela waktu 5 menit; body webhook ≤ 16 KB; endpoint webhook tidak memakai token keranjang
- Konsistensi: semua perubahan status + stok dalam satu transaksi; kunci stok berurutan (ADR 0002); job memakai `FOR UPDATE SKIP LOCKED`

## Di luar cakupan
- Penyedia pembayaran nyata, redirect/UI pembayaran, refund otomatis
- Notifikasi email/SMS
- Pembatalan oleh pelanggan atau CS (status `CANCELLED`)
- Pembersihan keranjang terbengkalai 30 hari dan anonimisasi data 2 tahun (job retensi terpisah)

## Pertanyaan terbuka
Tidak ada. Dikonfirmasi PO saat G1 (ditanyakan langsung di sesi):
- [DIKONFIRMASI] Webhook `PAID` terlambat untuk order kedaluwarsa (AC-003-8) — default: catat `PAID_LATE`, order tetap `EXPIRED`, refund manual.
- [DIKONFIRMASI] Webhook untuk `provider_ref` tidak dikenal (AC-003-9) — default: 200 + catat `UNKNOWN_REFERENCE`.
- [DIKONFIRMASI] Jumlah tidak cocok (AC-003-5) — default: 200, pembayaran `MISMATCH`, order tidak berubah.
- [DIKONFIRMASI] Interval job kedaluwarsa — default: 30 detik.
- [DIKONFIRMASI] Retensi catatan webhook — default: 1 tahun.

## Riwayat perubahan
| Tanggal | Perubahan | Dampak (AC/tugas/kontrak) | Disetujui |
|---|---|---|---|
| 2026-12-04 | Draf awal | — | — |
| 2026-12-04 | G1 disetujui: bayar telat → `PAID_LATE` + refund manual; 3 default webhook; job 30 s, catatan webhook 1 tahun, idempotency 24 jam | — | PO, 2026-12-04 14:53 WIB (di sesi) |
| 2026-12-06 | Tafsir "tanpa 5xx" pada uji konkurensi (AC-003-11 / TC-003-18): 503 `UNAVAILABLE` (lock_timeout 500 ms) adalah respons yang aman diulang sesuai kontrak; test mengulang dengan key/event yang sama (maks 3×) dan hasil akhir harus sukses, status 5xx lain tetap gagal. Properti tanpa deadlock dijaga `stock.TestLockOrderedLocksInProductIDOrder`; batas retry menangkap deadlock sistematis | Test TC-003-18 | PO, 2026-12-06 16:15 WIB (di sesi) |
