# Ringkasan pilot — fitur 003 Pembayaran & kedaluwarsa order (tingkat Besar)

Diukur terhadap standar **v1.17** (friksi F1–F19 dari fitur 001–002 sudah diterapkan). Semua waktu diambil dari timestamp git/GitHub (WIB), bukan dari ingatan (aturan v1.17, 9). Sumber rinci: `docs/pilot/LOG.md` langkah 49–65.

## Hasil utama dan perbandingan dengan fitur 002

| | Fitur 002 (Besar, v1.14) | Fitur 003 (Besar, v1.17) |
|---|---|---|
| Waktu dinding (spec → PR terakhir merge) | 2 j 52 m (±1 j 10 m tanpa jeda) | 4 j 28 m (14:44 → 19:12), termasuk tunggu PR #22 **2 j 25 m**; **±2 j 03 m tanpa tunggu itu** |
| Kerja agen (perkiraan dari commit) | ±39 m | **±1 j 40 m** (lihat tabel fase; T4 mulai tidak tercatat) |
| Tunggu gerbang manusia (PR dibuka → merge) | ±41 m | 2 j 56 m; **±31 m tanpa PR #22** |
| PR | 6 (0 salah base) | 7 dibuka, 6 merge, **1 ditutup** (gitleaks, F21), 0 salah base, 0 bertumpuk |
| Kode produksi | 1.114 baris Go + 80 SQL | 1.172 baris Go `internal/payment` + 61 `internal/idempotency` + 105 `internal/stock` + 38 SQL |
| Test | 1.426 baris | 1.782 baris `internal/payment` (48 fungsi) + 270 `internal/stock`; proyek total 5.264 baris, 167 fungsi |
| Test case otomatis | 31/31 | **26/26** + `TestDecideTable` (seluruh tabel keputusan webhook) |
| Coverage (`-coverpkg=./...`) | 89,3% | 90,3% |
| NFR (CI) | p95 checkout 4,99 ms | p95 webhook **4,39 ms** (ambang 200 ms), 3.000 pembayaran PAID tepat sekali, 0 oversell; job 1.000 order 26 ms (ambang 5 s) |
| Review subagent | 2 (keamanan), 4 temuan perlu perbaikan | **4/4 tugas kode** (T1 `reviewer`, T2–T4 `security`): **0 BLOCKER, 10 perlu perbaikan, 17 saran** |
| Uji mutasi oleh penulis | Tidak ada | T3: 13 + 4, T4: 11 + 5 mutasi; 3 lolos lalu ditambal test |
| Keputusan PO | 4 penyimpangan "disetujui" lewat merge tanpa komentar (F13) | **6 keputusan, semuanya dijawab di sesi**: G1, plan, G2, perilaku PAID setelah `expires_at`, cara menangani gitleaks, UAT |
| Komentar review manusia | 0 | 0 |
| UAT (G8) | Diterima berdasarkan eksekusi agen (C1–C9) | Diterima berdasarkan eksekusi agen (P1–P9, build `main`, DB baru; ditanyakan di sesi) |

## Waktu per fase (git/GitHub)

| Fase / tugas | Agen | Gerbang |
|---|---|---|
| Spec + plan + ADR 0003 + kontrak + test-cases + tasks | 14:44 → 15:00 (±16 m, termasuk G1, review plan, G2 di sesi) | PR #18: 1 m |
| T1 `internal/stock`, migrasi 0004, kode error, konfigurasi + review `reviewer` | 15:01 → 15:14 (±13 m) | PR #19: 5 m |
| T2 mulai bayar + review `security` | 15:19 → 15:29 (±10 m) | PR #20: 4,5 m |
| T3 webhook + uji mutasi + review `security` + keputusan PO | 15:33 → 15:49 (±16 m) | PR #21 ditutup (gitleaks) |
| T3 penyusunan ulang riwayat (keputusan PO) | 15:49 → 16:01 (±12 m) | PR #22: **2 j 25 m** |
| T4 job kedaluwarsa + uji mutasi + review `security` | mulai di branch lokal sebelum merge #22 (tidak tercatat) → 18:46; commit merah 18:27 | PR #23: 15 m |
| T5 load test webhook, kinerja job, runbook, UAT P1–P9 | 19:01 → 19:07 (±6 m) | PR #24: 5 m |
| UAT (G8) | Eksekusi P1–P9 oleh agen ±5 m | Di sesi |

Waktu agen per tugas naik dibanding 002 (T3 ±16 m vs ±12 m; T4 ±19 m+ vs ±6 m). Penyebab utamanya adalah langkah baru v1.17: review subagent di setiap tugas, uji mutasi sebelum review, dan siklus test-merah-dulu untuk setiap temuan. Satu-satunya tunggu panjang (PR #22) tidak menghentikan kerja: agen tidak membuka PR bertumpuk dan mengerjakan T4 di branch lokal.

## Yang ditangkap, dan oleh siapa

| Temuan | Ditangkap oleh | Akibat bila lolos |
|---|---|---|
| `Config` di log JSON membocorkan rahasia webhook dan password `DATABASE_URL` (`slog` mengabaikan `String()`) | Review `reviewer` T1 | Rahasia di log produksi |
| Test "tanpa deadlock" tetap hijau tanpa `ORDER BY`; versi pertama penggantinya masih 50% bergantung rencana query | Review `reviewer` T1, lalu uji mutasi agen | Regresi urutan kunci (deadlock) tak terdeteksi |
| Label TC-003-26 pada test yang belum menguji kewajiban rahasia | Review `reviewer` T1 | Klaim cakupan palsu |
| Test 503 lolos tanpa `lock_timeout`; test konkurensi lolos tanpa kunci order (lapis pengaman kedua menutupi lapis pertama) | Review `security` T2 | Jaminan kunci tidak terjaga test |
| UUID huruf besar → 422, padahal seharusnya replay | Review `security` T2 | Klien gagal mengulang permintaan |
| Webhook "tanpa kunci order" lolos mutasi (jalur PAID tetap menunggu di `UPDATE orders`) | **Uji mutasi agen sebelum review** (T3) | Urutan kunci terbalik dengan job (deadlock) |
| Event bertanda tangan valid berisi NUL → 500 permanen + 2 baris log | Review `security` T3 (probe) | Penyedia mengirim ulang tanpa henti; pelanggaran kontrak |
| Jumlah yang benar-benar dibayar tidak tercatat untuk `MISMATCH`/`PAID_LATE` | Review `security` T3 | CS tidak tahu jumlah refund |
| Key JSON huruf besar/duplikat diterima (sempat membuat order PAID) | Review `security` T3 (probe) | Parser differential dengan penyedia |
| PAID setelah `expires_at` sebelum job: kalimat plan ambigu | Review `security` T3 → **keputusan PO di sesi** | Perilaku uang tanpa keputusan |
| Konstanta rahasia uji sintetis menyerupai kunci | CI gitleaks (setelah push) | PR #21 harus diganti (F21) |
| 500 palsu di TC-003-18: 10 pool test sekaligus menghabiskan `max_connections` | Agen (log debug) | Diagnosis salah sebagai bug kode |
| Data race di test job | `-race` | Test tidak deterministik |
| 2 mutasi lolos (tanpa `SKIP LOCKED`; pembayaran final ikut EXPIRED) | **Uji mutasi agen** (T4) | Job menunggu kunci; status pembayaran rusak |
| Stok sibuk menghentikan seluruh putaran job, termasuk pembersihan | Review `security` T4 (probe) | Stok semua produk tertahan saat flash sale |
| Satu order dengan stok rusak memblokir semua kedaluwarsa selamanya, tanpa alarm | Review `security` T4 (probe) | Kebocoran stok diam-diam |
| Job memegang kunci order sambil menunggu stok → webhook 503 | Review `security` T4 (probe) | Pelanggaran AC-003-11 di bawah beban |
| TC-003-18 vakum: satu pihak selalu menang (tanpa `-race` webhook, dengan `-race` job) | Review `security` T4 | Balapan yang diklaim tidak pernah teruji |

**Pola:** tanpa uji mutasi (T1, T2), temuan terpenting subagent adalah test yang tidak membuktikan klaimnya. Setelah agen menjalankan uji mutasi sendiri sebelum review (T3, T4), subagent tidak lagi menemukan test lemah biasa. Temuannya bergeser ke celah perilaku (validasi input, audit uang) dan ketahanan saat bertabrakan dengan jalur lain (kontensi, data rusak), yang hanya terlihat lewat probe skenario. Dari 10 temuan perlu perbaikan, **0 terbukti salah**: semuanya direproduksi dengan test merah sebelum diperbaiki.

## Efek aturan baru v1.17

| Aturan v1.17 (asal friksi) | Teramati di fitur 003 |
|---|---|
| Keputusan gerbang ditanyakan di sesi; checkbox PR tidak dihitung (F13) | **Berhasil.** 6/6 keputusan dijawab di sesi, termasuk 2 yang muncul di tengah implementasi. Tidak ada lagi penyimpangan yang "disetujui" lewat merge diam. |
| Review subagent wajib untuk tingkat Besar (F17) | **Berhasil.** Dijalankan di 4/4 tugas kode dan menemukan 10 masalah yang lolos dari test-first, `-race`, uji konkurensi 20×, dan (di T3–T4) uji mutasi. |
| Tanpa PR bertumpuk (F10) | **Berhasil**, termasuk dalam kondisi sulit: PO berkata "lanjutkan" saat PR #22 belum di-merge. Agen bekerja di branch lokal lalu rebase setelah merge. |
| Waktu dari git/GitHub (F19) | **Berhasil.** Dua baris log yang sempat ditulis dengan perkiraan dikoreksi dari GitHub sebelum commit; ringkasan ini sepenuhnya dari timestamp. |
| Validasi kontrak otomatis (F15) | Berjalan; kontrak 003 tervalidasi sejak ditulis dan respons nyata diuji (TC-003-24). |
| Lingkungan test = parameter runtime produksi (F16) | Berjalan; temuan `lock_timeout` di T2/T4 bisa direproduksi karena itu. |

## Definition of Done fitur 003

| Butir DoD (standar 10) | Status |
|---|---|
| Semua tugas selesai dan tertaut ke PR | ✓ T1–T5 → PR #19, #20, #22 (pengganti #21), #23, #24 |
| Setiap AC punya TC disetujui QA dengan bukti sesuai kelas | ✓ 14 AC → 26 TC otomatis, lulus (pemetaan di `test-cases.md`) |
| Kontrak API sesuai `contracts/` | ✓ contract test mulai bayar dan webhook |
| Lolos G3–G6, G8 | Sebagian: G3–G5 ✓, review profil Penuh ✓ (4 review subagent); G6 merge PO tanpa komentar; G8 diterima berdasarkan eksekusi agen |
| Matriks ketertelusuran | Sebagian: BR → REQ → AC → TC → test lengkap; `trace.md` terpisah tidak dibuat |
| Anggaran sumber daya | ✓ load test webhook di CI, kinerja job, EXPLAIN query job dan lookup webhook |
| Spec, plan, ADR, runbook diperbarui | ✓ plan diperjelas (keputusan PO), ADR 0003 catatan implementasi, runbook pembayaran |
| Monitoring & alert | Sebagian: metrik lengkap (`webhook_result_total`, `expiry_job_skipped_total`, `expiry_job_errors_total`, …); alert belum (tanpa lingkungan nyata) |
| Release notes; versi | ✗ belum ada rilis/tag |

## Friksi baru dari fitur 003 (lanjutan F1–F19)

| # | Ringkas | Usulan untuk standar |
|---|---|---|
| F20 (5 kemunculan) | Test properti kritis (urutan kunci, `lock_timeout`, kunci order, balapan job/webhook) lolos walau implementasinya dirusak, atau lolos secara vakum karena satu cabang balapan tidak pernah terjadi | Untuk properti kritis, PR wajib menyertakan bukti uji mutasi (rusak implementasi → test merah) **dan** bukti setiap cabang balapan benar-benar terjadi; review subagent tetap wajib karena celah ketahanan tidak tertangkap mutasi |
| F21 | Rahasia uji sintetis yang menyerupai kunci baru ditangkap gitleaks di CI setelah push, sehingga riwayat PR harus disusun ulang | Rahasia uji berentropi rendah atau dibangkitkan saat test; pemindai rahasia juga di hook pre-commit lokal |

Kandidat tambahan (belum friksi, perlu satu kemunculan lagi):
- Kegagalan koneksi pool (mis. 53300) dipetakan ke 500, bukan 503 yang aman diulang.
- Test berbagi satu PostgreSQL lokal dengan `max_connections` 100. Batas koneksi per test perlu didokumentasikan.

## Keterbatasan (jujur)

1. Token/biaya tidak terukur; `/cost` tidak dicatat.
2. Masih **tidak ada review manusia substantif** di 24 PR proyek ini; semua temuan review berasal dari subagent dan CI.
3. UAT ketiga fitur tanpa eksekusi manusia.
4. Waktu mulai T4 tidak tercatat (dikerjakan di branch lokal sebelum PR #22 di-merge), jadi kerja agen ±1 j 40 m adalah perkiraan bawah.
5. Tunggu PR #22 (2 j 25 m) mendominasi waktu dinding. Ini ketersediaan PO, bukan proses, dan membuat perbandingan waktu dinding dengan 002 tidak setara.
6. Agen review CI (4.1) masih nonaktif (menunggu secret dari pengguna). Akurasi subagent sebagai proxy: 0/10 temuan perlu perbaikan terbukti salah.
7. Eval lapis 2–3 (9.1) belum dijalankan.

## Status rollout tahap 1 (9.1) dan rekomendasi

| Syarat keluar tahap 1 | Status |
|---|---|
| Dry-run 1 fitur Sedang | ✓ fitur 001 |
| Dry-run 1 fitur Besar | ✓ fitur 002 (v1.14), fitur 003 (v1.17) |
| Lapis 1–3 lulus | Lapis 1: 21 friksi teridentifikasi, 6 aturan v1.17 terverifikasi efektif; lapis 2–3 belum |
| Temuan salah agen review < 30% | Proxy subagent: 0/14 salah (002 + 003); agen CI belum aktif |

**Rekomendasi:** aturan v1.17 terbukti efektif di fitur Besar kedua dan bisa dipertahankan. Langkah berikutnya:
1. Terbitkan **v1.18** dengan F20 (bukti uji mutasi dan bukti cabang balapan untuk properti kritis) dan F21 (pemindai rahasia lokal, rahasia uji berentropi rendah).
2. Aktifkan agen review CI dan jalankan eval lapis 2–3 sebelum masuk tahap 2.
