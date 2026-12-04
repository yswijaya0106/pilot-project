# Test cases 003 — Pembayaran dan kedaluwarsa order
Disetujui QA (profil Minimal: PO): PO, 2026-12-04 15:00 WIB (G2, di sesi) · Sinkron ke: tidak ada · Eksekusi: 2026-12-04, semua lulus (CI `ci` + `load`; TC-003-21 juga dijalankan lokal)

Disusun dari spec 003 (14 AC): partisi ekuivalen dan nilai batas (jendela waktu, tanda tangan), decision table (status webhook × status pembayaran × status order × jumlah cocok), state transition (order, pembayaran), error guessing (replay, race job vs webhook, rilis ganda). Rahasia uji sintetis; tidak ada rahasia nyata di repo.

| TC | AC | Judul | Jenis | Prioritas | Prasyarat & data | Langkah | Hasil diharapkan | Eksekusi | Status |
|----|----|-------|-------|-----------|------------------|---------|------------------|----------|--------|
| TC-003-1 | AC-003-1 | Mulai bayar | Positif | Tinggi | Order PENDING_PAYMENT total 300.000 | POST payments dengan token + key | 201; status PENDING; `provider_ref` `fp_` + 22 karakter; amount 300.000 IDR | Auto-API | dieksekusi-lulus |
| TC-003-2 | AC-003-1 | Mulai bayar idempoten | Positif | Tinggi | Setelah TC-003-1 | Ulangi dengan key sama | 201 body identik; tetap 1 baris payments | Auto-API | dieksekusi-lulus |
| TC-003-3 | AC-003-2 | Order tidak bisa dibayar | Negatif | Tinggi | Order PAID; order EXPIRED; order lewat `expires_at` tetapi job belum jalan | POST payments | 409 `ORDER_NOT_PAYABLE` untuk ketiganya | Auto-API | dieksekusi-lulus |
| TC-003-4 | AC-003-2 | Sudah ada pembayaran aktif | Negatif | Tinggi | Pembayaran PENDING ada | POST payments key baru; juga 2 permintaan bersamaan key berbeda | 409 `PAYMENT_IN_PROGRESS`; bersamaan: tepat satu 201 | Auto-API | dieksekusi-lulus |
| TC-003-5 | AC-003-2 | Tanpa token / token lain | Negatif | Tinggi | Order milik keranjang A | POST payments tanpa token, token keranjang B | 404 `ORDER_NOT_FOUND` identik | Auto-API | dieksekusi-lulus |
| TC-003-6 | AC-003-3 | Verifikasi tanda tangan | Negatif | Tinggi | — | Tanda tangan benar; salah 1 karakter; rahasia lain; kosong; bukan hex; huruf besar | Hanya yang benar lolos | Auto-Unit | dieksekusi-lulus |
| TC-003-7 | AC-003-3 | Jendela waktu | Batas | Tinggi | Jam diinjeksi | ts = now ± 299 s; ± 301 s; bukan angka | ±299 lolos; ±301 dan bukan angka ditolak | Auto-Unit | dieksekusi-lulus |
| TC-003-8 | AC-003-3 | Webhook tidak valid tidak mengubah apa pun | Negatif | Tinggi | Pembayaran PENDING | Webhook PAID dengan tanda tangan salah | 401 `INVALID_SIGNATURE`; payments, orders, stock, webhook_events tidak berubah | Auto-API | dieksekusi-lulus |
| TC-003-9 | AC-003-4 | Webhook PAID | Positif | Tinggi | Order 2 × A; on_hand 5, reserved 2 | Webhook PAID valid jumlah cocok | 200; payment & order PAID; A on_hand 3, reserved 0; riwayat `PENDING_PAYMENT → PAID` ('payment') | Auto-API | dieksekusi-lulus |
| TC-003-10 | AC-003-5 | Jumlah / mata uang tidak cocok | Negatif | Tinggi | Pembayaran PENDING 300.000 | Webhook PAID 299.999; webhook PAID mata uang USD | 200; payment MISMATCH; order tetap PENDING_PAYMENT; stok tidak berubah | Auto-API | dieksekusi-lulus |
| TC-003-11 | AC-003-6 | Webhook FAILED lalu bayar lagi | State | Tinggi | Pembayaran PENDING | Webhook FAILED; lalu POST payments key baru | 200; payment FAILED; order PENDING_PAYMENT; pembayaran baru 201 | Auto-API | dieksekusi-lulus |
| TC-003-12 | AC-003-7 | Event duplikat berurutan dan bersamaan | Non-fungsional | Tinggi | Pembayaran PENDING | Kirim event sama 2× berurutan; 10× bersamaan | Semua 200; stok dikurangi tepat sekali; 1 baris webhook_events | Auto-API | dieksekusi-lulus |
| TC-003-13 | AC-003-8 | Bayar terlambat | State | Tinggi | Order EXPIRED oleh job; pembayarannya EXPIRED (lihat catatan) | Webhook PAID valid | 200; payment `PAID_LATE`; order EXPIRED; stok tidak berubah | Auto-API | dieksekusi-lulus |
| TC-003-14 | AC-003-9 | Referensi tidak dikenal | Negatif | Sedang | — | Webhook valid untuk `fp_` acak | 200; webhook_events result `UNKNOWN_REFERENCE`; tidak ada perubahan lain | Auto-API | dieksekusi-lulus |
| TC-003-15 | — | Webhook untuk pembayaran yang sudah final | State | Sedang | Payment PAID | Webhook FAILED (event baru) | 200; result `IGNORED`; payment tetap PAID | Auto-API | dieksekusi-lulus |
| TC-003-16 | AC-003-10 | Job kedaluwarsa | Positif | Tinggi | 3 order PENDING_PAYMENT, 2 lewat `expires_at`, masing-masing dengan pembayaran PENDING | Jalankan satu putaran job | 2 order EXPIRED, pembayarannya EXPIRED, `reserved` berkurang sesuai; riwayat ('expired'); order ketiga tidak berubah | Auto-API | dieksekusi-lulus |
| TC-003-17 | AC-003-11 | Dua job bersamaan | Non-fungsional | Tinggi | 200 order kedaluwarsa | 2 putaran job bersamaan | Semua 200 order EXPIRED tepat sekali; `reserved` akhir = sebelum − total kuantitas; tanpa error | Auto-API | dieksekusi-lulus |
| TC-003-18 | AC-003-11 | Webhook PAID bersamaan dengan job | Non-fungsional | Tinggi | 50 order tepat kedaluwarsa dengan pembayaran PENDING | Webhook PAID untuk semuanya bersamaan dengan job, diulang 10 putaran | Setiap order tepat satu status akhir (PAID atau EXPIRED dengan payment PAID_LATE); `on_hand`/`reserved` konsisten dengan status akhir; tanpa deadlock/5xx | Auto-API | dieksekusi-lulus |
| TC-003-19 | AC-003-12 | Log webhook bersih | Non-fungsional | Tinggi | Logger ke buffer | Webhook valid, duplikat, tanda tangan salah, tidak dikenal | 1 baris log per webhook (event_id, hasil, alasan); tidak ada rahasia, tanda tangan, body mentah | Auto-API | dieksekusi-lulus |
| TC-003-20 | AC-003-13 | Pembersihan idempotency | Positif | Sedang | Baris berumur 25 jam dan 1 jam | Jalankan job | Hanya yang 25 jam terhapus | Auto-API | dieksekusi-lulus |
| TC-003-21 | AC-003-14 | Beban webhook | Non-fungsional | Tinggi | 3.000 pembayaran PENDING | k6: 50 webhook valid/detik × 60 s | p95 < 200 ms; 0 × 5xx; 0 iterasi terbuang | Auto-API | dieksekusi-lulus |
| TC-003-22 | AC-003-14 | Kinerja job | Non-fungsional | Tinggi | 1.000 order kedaluwarsa | Jalankan job sampai habis | Selesai ≤ 5 s; semua EXPIRED | Auto-API | dieksekusi-lulus |
| TC-003-23 | — (keamanan) | Body webhook besar / tidak valid | Negatif | Sedang | — | Body 17 KB; field tak dikenal; status `REFUNDED` (tanda tangan valid) | 400 `VALIDATION_ERROR`; tidak ada perubahan | Auto-Unit | dieksekusi-lulus |
| TC-003-24 | AC-003-1, -2, -3 | Respons sesuai kontrak | Positif | Tinggi | — | Validasi respons nyata vs `payment.yaml` | Semua valid | Auto-API | dieksekusi-lulus |
| TC-003-25 | — (regresi) | Checkout tetap benar setelah refactor stok | Regresi | Tinggi | — | Seluruh test fitur 002 | Hijau | Auto-API | dieksekusi-lulus |
| TC-003-26 | — (konfigurasi) | Rahasia webhook wajib | Negatif | Tinggi | — | Startup tanpa `FAKEPAY_WEBHOOK_SECRET`; rahasia < 32 byte | Startup gagal dengan pesan tanpa nilai rahasia | Auto-Unit | dieksekusi-lulus |

Catatan TC-003-13: urutan nyata adalah job membuat order EXPIRED dan pembayaran PENDING-nya EXPIRED; webhook PAID yang datang setelahnya menemukan pembayaran berstatus EXPIRED (bukan PENDING). Sesuai AC-003-8, kasus ini dicatat `PAID_LATE` (bukan `IGNORED`), karena uang pelanggan sudah diterima dan harus dikembalikan.

Jenis: Positif | Negatif | Batas | State | Non-fungsional | Regresi | UX
Eksekusi: Auto-Unit | Auto-API | Auto-E2E | Manual | Kandidat-Auto
Status: draft | disetujui | otomatis | dieksekusi-lulus | dieksekusi-gagal

## Ringkasan
- 26 TC: Auto-Unit 4, Auto-API 22; 4 TC konkurensi nyata (TC-003-4, -12, -17, -18); 1 regresi (seluruh fitur 002).
- Setiap AC punya ≥ 1 TC; decision table webhook tercakup oleh TC-003-8..15.

## Pemetaan otomasi
| TC | Test |
|----|------|
| TC-003-1..5 | `internal/payment/start_test.go` (`TestTC003_1_…` s.d. `TestTC003_5_…`, termasuk `TestTC003_4_ConcurrentStartsCreateOne`) |
| TC-003-6, -7 | `internal/payment/signature_test.go` (+ `TestDecideTable`: seluruh tabel keputusan webhook) |
| TC-003-8..15, -19, -23 | `internal/payment/webhook_test.go` |
| TC-003-16..18, -20, -22 | `internal/payment/expiry_test.go` |
| TC-003-21 | `loadtest/webhook.js` + `loadtest/seed-payments.sql`, workflow `load` (lokal: p95 3,58 ms, 0 gagal, 3.000 PAID tepat sekali) |
| TC-003-24 | `internal/payment/contract_test.go` (mulai bayar dan webhook) |
| TC-003-25 | Seluruh test fitur 002 (`internal/order`, `internal/cart`) tetap hijau setelah refactor `internal/stock` dan `internal/idempotency` |
| TC-003-26 | `internal/platform/config/config_test.go`, `cmd/api/main_test.go` |
