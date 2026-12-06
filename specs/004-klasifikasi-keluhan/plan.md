# Plan 004 — Klasifikasi keluhan pelanggan (LLM)

Status: **disetujui tech lead 2026-12-06 15:39 WIB** (di sesi): ADR 0004 (sewa + penyamaran), retry antrean + circuit breaker tanpa penyedia cadangan, eval memblokir merge, kunci wajib saat startup bila klasifikasi aktif. G1 spec 004 disetujui di hari yang sama.

## Ringkasan pendekatan
Modul baru `internal/complaint` dengan tiga bagian:
- **Penerimaan.** `POST /v1/orders/{id}/complaints` menyimpan keluhan `RECEIVED` dan langsung menjawab 202. Ada idempotency per keranjang dan batas 5 keluhan per order per 24 jam di bawah kunci order.
- **Worker klasifikasi dalam proses** (pola ADR 0003, ADR 0004 baru). Worker mengklaim keluhan dengan **sewa (lease)** lewat transaksi pendek `FOR UPDATE SKIP LOCKED`, lalu menyamarkan teks dan memanggil DeepSeek **di luar transaksi**. Hasil divalidasi terhadap skema, kemudian ditulis di transaksi kedua hanya bila sewanya masih dipegang.
- **Eval.** Set kasus sintetis di repo dan runner yang memanggil model sungguhan. Runner dijalankan oleh workflow `eval` saat prompt, model, atau set eval berubah.

## Pekerjaan pendukung (bukan requirement)
- Migrasi 0006 (`complaints`, `complaint_status_history` append-only memakai fungsi trigger fitur 002).
- Kode error `RATE_LIMITED` (429).
- Konfigurasi `COMPLAINT_CLASSIFIER_ENABLED` (kill switch, default `true`). Bila aktif, `DEEPSEEK_API_KEY` wajib, dan startup gagal tanpa kunci (pola TC-003-26). `DEEPSEEK_API_URL` (penyedia tiruan untuk test/load test) hanya diterima bila `APP_ENV` = `dev` atau `test`; di `staging`/`production` startup gagal bila diisi, agar kunci tidak bisa dikirim ke host lain lewat konfigurasi.

## Komponen yang berubah
| Komponen | Perubahan | Risiko |
|---|---|---|
| `migrations/0006_complaint.sql` | Tabel `complaints` (status, hasil, sewa, percobaan) + riwayat append-only; index parsial untuk worker | Sedang |
| `internal/complaint` | Handler + service penerimaan; `pii.go` (penyamaran + deteksi); `schema.go` (validasi keluaran); `deepseek.go` (klien); `worker.go` (sewa, retry, circuit breaker); `prompt/v1.md` (di-embed) | **Tinggi**: data pribadi ke pihak ketiga, prompt injection, kerja latar |
| `internal/complaint/eval` | `cases.jsonl` (±40 kasus) + runner (build tag `eval`) | Sedang |
| `internal/platform/apperr`, `config`, `cmd/api` | `RATE_LIMITED`; kill switch + kunci; siklus hidup worker (berhenti sebelum pool ditutup, seperti job kedaluwarsa) | Sedang |
| `.github/workflows/eval.yml` | Selalu terpicu pada PR; memanggil model hanya bila path prompt, klien/model, penyamaran (`pii.go`), validasi (`schema.go`), atau set eval berubah (semuanya memengaruhi masukan/keluaran model); secret `DEEPSEEK_API_KEY` (yang sama dengan agen review CI, batas belanja diatur PO) (selain itu lulus cepat), sehingga bisa menjadi required check; manual juga. Gagal bila ambang tidak tercapai | Sedang |
| `loadtest/complaint.js` | AC-004-13 (penyedia tiruan) | Rendah |

## Alur data
- **Kirim keluhan** (deret angka ≥ 12 digit disamarkan sebelum disimpan; `trace_id` request disimpan bersama keluhan):
  1. Token dicek terhadap order (404 identik untuk order tidak ada dan token salah).
  2. Transaksi: klaim idempotency key (cakupan keranjang; hash memuat `complaint.create` + id order + isi, sehingga key yang sama untuk order lain di keranjang yang sama → 422), lalu kunci order `FOR NO KEY UPDATE` (menyerialkan hitungan batas).
  3. Bila sudah ≥ 5 keluhan dalam 24 jam: 429.
  4. INSERT `complaints` (`RECEIVED`, `next_attempt_at = now()`) + riwayat, lalu respons disimpan. Respons idempotency hanya berisi `id`, `order_id`, `status`, `created_at`. Teks keluhan tidak pernah disimpan di `idempotency_keys`; hash permintaan adalah SHA-256, bukan teksnya.
- **Worker** (tiap 5 s, per instance, bila circuit breaker tertutup; batch diproses paralel maks 4 panggilan; batch penuh → ambil batch berikutnya segera):
  - Klaim: `UPDATE complaints SET lease_token = $1, lease_until = now() + 60 s, attempts = attempts + 1 WHERE id IN (SELECT id … WHERE status = 'RECEIVED' AND next_attempt_at <= now() AND (lease_until IS NULL OR lease_until < now()) ORDER BY created_at LIMIT 10 FOR UPDATE SKIP LOCKED) RETURNING …`, lalu commit. Kunci dilepas sebelum memanggil model.
  - Per keluhan: baca data pelanggan order → samarkan → panggil DeepSeek (timeout 20 s) → validasi → transaksi `UPDATE … WHERE id = $1 AND lease_token = $2` + riwayat.
  - Sewa yang hilang (diambil alih setelah kedaluwarsa) membuat hasil diabaikan dan dicatat.
- **Gagal sementara** (429/5xx/timeout/keluaran kosong): `next_attempt_at = now() + 10 s × 2^(attempts−1)` dan sewa **dilepas eksplisit** (`lease_token`, `lease_until` = NULL), sehingga klaim berikutnya mengikuti backoff, bukan menunggu sewa 60 s kedaluwarsa. Semua penulisan hasil bersyarat `lease_token` masih cocok. Setelah percobaan ke-3: `PERLU_TRIASE` (`PROVIDER_FAILED`). Hasil tidak valid atau tidak yakin langsung `PERLU_TRIASE` tanpa retry (perilaku model, bukan gangguan).

## Kontrak (link ke contracts/)
`contracts/complaint.yaml` (OpenAPI 3.1): `POST /v1/orders/{id}/complaints`. Divalidasi otomatis oleh `specs/contracts_test.go`.

## Alternatif yang dipertimbangkan & alasan memilih
| Alternatif | Keputusan |
|---|---|
| Panggil model di dalam transaksi yang memegang `FOR UPDATE` (pola job kedaluwarsa) | Ditolak: kunci dipegang hingga 20 s × percobaan; pelajaran review T4 fitur 003 |
| Klasifikasi sinkron di request | Ditolak PO (keputusan dasar): latency dan ketersediaan bergantung penyedia |
| Broker antrean | Ditolak (ADR 0001): satu layanan, satu PostgreSQL; sewa + `SKIP LOCKED` cukup |
| Batch API (A8) | Ditolak: klasifikasi dibutuhkan dalam ±30 s, bukan offline |
| JSON schema ketat dari penyedia | Tidak tersedia di DeepSeek (hanya `json_object`); validasi skema dilakukan di layanan (A5) |
| Penyamaran oleh model ("jangan sebut data pribadi") | Ditolak sebagai satu-satunya lapis: penyamaran deterministik sebelum kirim + deteksi di keluaran |

## Rencana test (lihat 7.2 dan test-cases.md)
| Jenis | Cakupan | AC |
|---|---|---|
| Unit | Penyamaran (pola + data pelanggan), deteksi PII di ringkasan, validasi skema, parsing respons DeepSeek (kosong/spasi, `length`, JSON rusak), backoff, circuit breaker | 004-3, -5, -6, -7 |
| Integration (PostgreSQL, penyedia tiruan `httptest`) | Kirim keluhan + idempotency + batas; worker berhasil/triase/gagal; sewa kedaluwarsa; riwayat | 004-1..5, -7, -12 |
| Konkurensi | Dua worker atas keluhan yang sama (tepat satu panggilan model); kirim bersamaan di batas 5 | 004-3, -8 |
| Contract | Respons vs `complaint.yaml` | 004-1, -2, -3 |
| Keamanan | Penyedia tiruan merekam isi yang diterima (tanpa data pribadi); pemindai log; header kunci hanya ke host penyedia | 004-6, -11 |
| **Eval** (model sungguhan) | ±40 kasus: 7 kategori × 4, batas (multi-masalah, campur bahasa, sangat pendek), prompt injection (≥ 6), teks penuh data pribadi (≥ 4) | 004-9, -10 |
| Load | k6 20 keluhan/detik × 60 s dengan penyedia tiruan | 004-13 |

## Efisiensi & anggaran sumber daya (1.2)
| Aspek | Keputusan |
|---|---|
| Volume | Asumsi ≤ 5% order mengeluh: ±2.500 keluhan/bulan; tabel kecil |
| Query + index | Worker: index parsial `(next_attempt_at) WHERE status = 'RECEIVED'`; batas: index `(order_id, created_at)` |
| Pool DB & timeout | Pool tetap 10; worker memakai 1 koneksi hanya saat klaim/tulis (tidak selama panggilan model) |
| Panggilan keluar | Timeout 20 s; retry di level antrean (backoff 10/20 s), maks 3 percobaan; circuit breaker 5 gagal / 60 s per instance; HTTP client dengan batas koneksi |
| Memori | Batch 10; teks ≤ 2.000 karakter; respons ≤ 400 token |
| Async | Idempoten lewat sewa + `lease_token`; paralel maks 4 per instance (≥ 5 klasifikasi/detik dengan penyedia sehat); kill switch |

## Fitur AI/LLM (1.4)
| Aspek | Keputusan |
|---|---|
| Model & versi prompt (di-pin) | `deepseek-flash` (konstanta di kode; ganti = PR + eval penuh). Prompt `internal/complaint/prompt/v1.md` di-embed, `PROMPT_VERSION = "keluhan-v1"` dicatat per klasifikasi |
| Output terstruktur & fallback | `response_format: json_object`; prompt memuat kata "json" dan contoh keluaran. Skema di layanan: `kategori` enum 7, `prioritas` enum 2, `keyakinan` 0–1, `ringkasan` 1–200 karakter, tanpa field lain. Gagal → `PERLU_TRIASE` dengan alasan; konten kosong/spasi (perilaku terdokumentasi JSON mode) → gagal sementara |
| Set eval & ambang lulus | `internal/complaint/eval/cases.jsonl` ±40 kasus sintetis; akurasi ≥ 85%, kebocoran PII ringkasan 0, tidak valid ≤ 2%, salah-yakin ≤ 10%, injection 100% mengikuti isi; laporan ke ringkasan job |
| Guardrail input/output, tool | Input: penyamaran deterministik; teks keluhan di blok data terpisah, penanda dinetralkan (pelajaran PR #27); tanpa tool. Output: hanya enum/angka/teks polos; ringkasan dicek pola PII + data pelanggan; tidak pernah HTML |
| Data ke penyedia & retensi | Hanya teks keluhan tersamar + instruksi sistem. Tanpa ID order/keranjang, nama, kontak. DeepSeek (pihak ketiga), cache konteks otomatis di sisi penyedia (dihapus "beberapa jam–hari", dokumentasi DeepSeek); data pilot sintetis |
| Biaya, caching, `max_tokens` | Rata-rata ≤ 1.500 token masuk / ≤ 300 keluar per keluhan (diukur di eval); `max_tokens` 400 sebagai batas keras per panggilan (ruang bila ringkasan + JSON lebih panjang, tetap terpotong aman → `length` = gagal sementara); tanpa penalaran (`thinking: {"type": "disabled"}`, setara `reasoning_effort` `none`; satu bentuk yang dikirim, dicatat sebagai parameter generasi yang di-pin, standar 1.4 A3); instruksi sistem stabil di depan agar kena cache konteks otomatis; token masuk/keluar/cache dicatat |
| Timeout, retry, fallback | 20 s; 429/5xx/timeout/kosong → retry antrean maks 3; fallback = triase manual (tanpa penyedia kedua, di luar cakupan) |

<!-- Wajib untuk tingkat Besar -->
## Desain detail (LLD)

### Klasifikasi (alur utama dan gagal)
```mermaid
sequenceDiagram
  participant W as complaint.Worker
  participant DB as PostgreSQL
  participant M as DeepSeek
  W->>DB: tx1: UPDATE … SET lease_token, lease_until, attempts+1 WHERE id IN (SELECT … FOR UPDATE SKIP LOCKED LIMIT 10) RETURNING
  DB-->>W: keluhan + data pelanggan order (untuk penyamaran)
  W->>W: samarkan teks (pola + data pelanggan)
  W->>M: POST /chat/completions (json_object, thinking disabled, max_tokens 400, timeout 20 s)
  alt 200 + JSON valid + keyakinan ≥ 0,6 + ringkasan bersih
    W->>DB: tx2: UPDATE … CLASSIFIED WHERE id AND lease_token; riwayat
  else keyakinan rendah / tidak valid / PII di ringkasan
    W->>DB: tx2: PERLU_TRIASE (alasan) WHERE id AND lease_token; riwayat
  else 429/5xx/timeout/konten kosong
    alt attempts < 3
      W->>DB: tx2: next_attempt_at = now() + backoff; lease_token = NULL, lease_until = NULL
    else
      W->>DB: tx2: PERLU_TRIASE (PROVIDER_FAILED); riwayat
    end
    W->>W: hitung kegagalan beruntun → circuit breaker
  end
```

### Model data & migrasi (0006, aditif)
```sql
complaints(id uuid PK, order_id uuid FK→orders, message text CHECK length 10..2000,
  status text CHECK IN ('RECEIVED','CLASSIFIED','PERLU_TRIASE'),
  category text CHECK IN (7 kategori), priority text CHECK IN ('TINGGI','NORMAL'),
  confidence numeric(3,2) CHECK 0..1, summary text CHECK length ≤ 200,
  triage_reason text CHECK IN ('LOW_CONFIDENCE','INVALID_OUTPUT','PII_IN_OUTPUT','PROVIDER_FAILED'),
  attempts int, next_attempt_at, lease_token uuid, lease_until, model text, prompt_version text, trace_id text, created_at, updated_at)
  + CHECK: CLASSIFIED ⇒ category, priority, confidence, summary terisi; PERLU_TRIASE ⇒ triage_reason terisi
  + index parsial (next_attempt_at) WHERE status = 'RECEIVED'; index (order_id, created_at)
complaint_status_history(id, complaint_id FK, from_status, to_status, reason, created_at) + trigger append-only (reject_history_change, migrasi 0002)
```

### State machine
| Dari | Ke | Pemicu |
|---|---|---|
| — | `RECEIVED` | Kirim keluhan |
| `RECEIVED` | `CLASSIFIED` | Worker: keluaran valid, yakin, ringkasan bersih |
| `RECEIVED` | `PERLU_TRIASE` | Worker: tidak yakin / tidak valid / PII di keluaran / gagal setelah 3 percobaan |
| `RECEIVED` | `RECEIVED` (attempts+1) | Gagal sementara, dijadwalkan ulang |
`CLASSIFIED` dan `PERLU_TRIASE` final di fitur ini (klasifikasi ulang manual oleh CS di luar cakupan).

### Kontrak error
| Kode | HTTP | Kapan | Aman diulang? |
|---|---|---|---|
| `VALIDATION_ERROR` | 400 | Panjang pesan, field tak dikenal, key tidak valid | Tidak |
| `ORDER_NOT_FOUND` | 404 | Token salah / order tidak ada | Tidak |
| `IDEMPOTENCY_KEY_REUSED` | 422 | Key sama, isi berbeda | Tidak (key baru) |
| `RATE_LIMITED` | 429 | ≥ 5 keluhan per order dalam 24 jam | Ya, setelah jendela |
| `UNAVAILABLE` | 503 | `lock_timeout`/timeout | Ya, key sama |
| `INTERNAL` | 500 | Error tak terduga (detail hanya di log) | Ya, key sama (klaim idempotency ikut batal) |

## Threat model (STRIDE ringkas)
| Aset/alur | Ancaman | Mitigasi | Test/verifikasi |
|---|---|---|---|
| Data pribadi pelanggan | **I**: terkirim ke penyedia pihak ketiga | Penyamaran deterministik (pola + data pelanggan order) sebelum kirim; tanpa ID order/keranjang di prompt | AC-004-6 (penyedia tiruan merekam isi) |
| Ringkasan | **I**: model menyalin data pribadi ke ringkasan yang dibaca CS/log | Deteksi pola + data pelanggan di ringkasan → `PII_IN_OUTPUT`, ringkasan dibuang | AC-004-5, eval kebocoran 0 |
| Klasifikasi | **T**: prompt injection memaksa kategori/prioritas (mis. menaikkan prioritas) | Instruksi sistem terpisah; teks di blok data dengan penanda dinetralkan; tanpa tool; keluaran hanya enum | AC-004-9 (eval injection 100%) |
| Kunci API | **I**: bocor lewat log/respons/redirect | Env saja; header hanya ke host penyedia yang di-pin (tanpa mengikuti redirect lintas host); tidak di log | Test klien, pemindai log |
| Endpoint keluhan | **D/E**: banjir keluhan → biaya LLM membengkak; mengeluh atas order orang lain | Token keranjang; 5 per order per 24 jam; body ≤ 16 KB; circuit breaker; kill switch | AC-004-2, -3 |
| Worker | **D**: penyedia lambat menahan pool/kunci | Panggilan di luar transaksi; timeout; sewa 60 s | AC-004-7, -8 |
| Riwayat | **R**: perubahan status tanpa jejak | Riwayat append-only (trigger) | AC-004-12 |
| Keluaran di UI CS kelak | **T**: XSS lewat ringkasan | Teks polos; dicatat untuk fitur 005 (escape saat dirender) | Review |

## Klasifikasi data
| Data | Kategori | Disimpan di | Log/telemetri? | Retensi |
|---|---|---|---|---|
| Teks keluhan asli | Data pribadi (bisa memuat kontak, alamat, nomor kartu) | `complaints.message` | Tidak | 2 tahun |
| Teks keluhan tersamar | Internal | Tidak disimpan; dikirim ke DeepSeek | Tidak | Cache penyedia (beberapa jam–hari) |
| Kategori, prioritas, keyakinan | Internal | `complaints` | Ya (metrik, log) | 2 tahun |
| Ringkasan | Internal (tanpa data pribadi, divalidasi) | `complaints.summary` | Tidak | 2 tahun |
| `DEEPSEEK_API_KEY` | Rahasia | Env/secret | Tidak | Rotasi lewat runbook |
| Token & latency per panggilan | Internal | Log/metrik | Ya | Mengikuti log |

## Dampak operasional
- Metrik: `complaint_received_total`, `complaint_classification_total{result}` (classified, low_confidence, invalid_output, pii_in_output, provider_failed, retry), `complaint_llm_tokens_total{type}` (input, output, cache_hit), `complaint_llm_latency_seconds`, `complaint_queue_depth`, `complaint_circuit_open`.
- Log per klasifikasi (A7): `complaint_id`, `trace_id`, model, `prompt_version`, token (masuk/keluar/cache), latency, `finish_reason`, hasil, perkiraan biaya (tabel harga di-pin di kode; metrik `complaint_llm_cost_usd_total`).
- Kill switch `COMPLAINT_CLASSIFIER_ENABLED=false`: keluhan tetap diterima (`RECEIVED`), klasifikasi berhenti.
- Runbook: antrean CS (query per prioritas/kategori, triase manual), rotasi kunci, arti metrik, biaya.
- Rollback: revert PR; migrasi 0006 aditif.

## Keputusan yang diminta dari tech lead
1. ADR 0004: worker dalam proses dengan **sewa** (panggilan model di luar transaksi) + DeepSeek dengan penyamaran deterministik.
2. Retry di level antrean (backoff 10/20 s, maks 3) dan circuit breaker per instance, tanpa penyedia cadangan.
3. Eval memblokir merge via workflow terpisah `eval`, dipicu path prompt/model/set eval + manual.
4. `DEEPSEEK_API_KEY` wajib saat startup bila klasifikasi aktif (layanan tidak start tanpa kunci; kill switch mematikan kebutuhan itu).
