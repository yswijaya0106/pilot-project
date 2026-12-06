# 0004 — Klasifikasi keluhan asinkron dengan sewa (lease), penyedia DeepSeek, dan penyamaran sebelum kirim
Status: Diterima · Tanggal: 2026-12-06 · Pemutus: tech lead (PO pada profil Minimal)

## Konteks
Spec 004 (BR-6) meminta keluhan pelanggan diklasifikasikan LLM untuk antrean CS. PO memutuskan (2026-12-06, di sesi) bahwa penyedianya DeepSeek dan klasifikasinya asinkron. Ada beberapa batasan:
- **Panggilan model lambat dan tidak andal:** detik sampai puluhan detik; 429/5xx.
- **Teks keluhan bisa memuat data pribadi dan prompt injection.**
- **Pelajaran dari fitur 003 (review security T4):** jangan memegang kunci baris sambil menunggu sesuatu yang lambat. Job kedaluwarsa memakai `FOR UPDATE SKIP LOCKED` di satu transaksi pendek, tetapi pola itu tidak cocok bila di tengahnya ada panggilan jaringan 20 detik.

## Keputusan
1. **Worker dalam proses** (seperti ADR 0003) memakai **sewa**:
   - Transaksi pendek mengklaim ≤ 10 keluhan `RECEIVED` lewat `FOR UPDATE SKIP LOCKED`, lalu menulis `lease_token` acak, `lease_until = now() + 60 s`, dan `attempts + 1`, kemudian commit.
   - Model dipanggil **di luar transaksi**.
   - Hasil ditulis di transaksi kedua dengan syarat `lease_token` masih cocok. Sewa yang kedaluwarsa (worker mati) bisa diambil instance lain; hasil dari sewa yang sudah hilang diabaikan.
2. **Gagal sementara** (429/5xx/timeout/konten kosong) dijadwalkan ulang dengan backoff, maksimal 3 percobaan, lalu `PERLU_TRIASE`. Circuit breaker per instance: 5 kegagalan beruntun → jeda 60 s. Kill switch `COMPLAINT_CLASSIFIER_ENABLED`.
3. **Penyedia DeepSeek** (`deepseek-flash`, `json_object`, tanpa penalaran, `max_tokens` 400). Sebelum dikirim, teks **disamarkan secara deterministik**: pola email/telepon/angka panjang ditambah data pelanggan order itu sendiri. Keluaran divalidasi skema dan diperiksa dari data pribadi di layanan.

## Alternatif yang ditolak
- **Model dipanggil di dalam transaksi `FOR UPDATE`:** kunci dan koneksi pool dipegang sampai 20 s × percobaan.
- **Status `PROCESSING` tanpa batas waktu:** worker yang mati meninggalkan keluhan macet selamanya. Sewa dengan `lease_until` pulih sendiri.
- **Broker antrean:** ditolak di ADR 0001. PostgreSQL + `SKIP LOCKED` cukup untuk skala ini.
- **Sinkron di request:** latency dan ketersediaan bergantung penyedia (ditolak PO).
- **Hanya meminta model "tidak menyebut data pribadi":** bukan kontrol. Penyamaran harus terjadi sebelum data keluar dari layanan.

## Konsekuensi
- **Positif:**
  - Tidak ada kunci atau koneksi yang dipegang selama panggilan model.
  - Aman untuk beberapa instance.
  - Penyedia mati tidak menggagalkan penerimaan keluhan.
  - Data pribadi tidak keluar dari layanan.
- **Negatif/utang:**
  - Bila worker mati setelah memanggil model dan sebelum menulis hasil, keluhan bisa diklasifikasikan dua kali (dua panggilan model). Ini jarang dan dibatasi oleh sewa 60 s.
  - Penyamaran berbasis pola bisa melewatkan bentuk data pribadi yang tidak dikenal. Mitigasinya: data pelanggan order disamarkan secara eksak, dan ada deteksi di keluaran.
- **Yang harus dipantau:**
  - `complaint_queue_depth` dan umur keluhan `RECEIVED` tertua (harus < 1 menit saat sehat).
  - `complaint_classification_total{result="provider_failed"}` dan `complaint_circuit_open`.
  - Token per klasifikasi.
