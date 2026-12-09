# Ringkasan pilot: fitur 004 Klasifikasi keluhan dengan LLM (tingkat Besar)

Fitur 004 diukur terhadap standar **v1.19**. Salinan v1.20.1 masuk lewat PR #29 sebelum implementasi dimulai. Ini fitur pertama yang memakai LLM di jalur produksi (DeepSeek `deepseek-flash`, prompt `keluhan-v1`), dan yang pertama dikerjakan dengan agen review CI aktif. Semua waktu diambil dari timestamp git/GitHub dalam WIB. Sumber rinci: `docs/pilot/LOG.md` langkah 70–78.

## Hasil utama dan perbandingan dengan fitur 003

| | Fitur 003 (Besar, v1.17) | Fitur 004 (Besar, v1.19) |
|---|---|---|
| Rentang kalender (branch spec → PR terakhir merge) | 4 j 28 m dalam satu hari | 2026-12-06 05:22 → 2026-12-07 15:58, dalam dua sesi dengan jeda malam. Waktu dinding tidak sebanding dengan 003 (lihat Keterbatasan) |
| Kerja agen per tugas kode (mulai menurut LOG → PR dibuka menurut GitHub; untuk 003: merah pertama → PR dibuka) | T2 ±10 m, T3 ±16 m, T4 ±19 m+ | T2 ±15 m, T3 ±1 j 21 m, T4 ±13 m (11:47 → 12:00, eval lalu review `security`; PR dibuka 11:52 di tengahnya, sehingga ukuran "→ PR dibuka" tidak berlaku), T5 ±25 m. T1 tidak bisa dibandingkan (lokal di atas PR #28) |
| PR dibuka → merge | ±31 m tanpa PR #22 | T2 20 m, T3 59 m, T4 **3 j 04 m**, T5 38 m. Rentang ini kini termasuk putaran perbaikan atas review agen CI, jadi bukan murni tunggu PO. T1 16 j 18 m dan fix #36 17 j 29 m melewati malam |
| PR | 7 dibuka, 6 merge, 1 ditutup | 9 merge (#28–#36): 1 dokumen, 1 salinan standar, 1 perbaikan test flaky, 5 tugas, 1 fix bug laten fitur 001. 0 salah base, 0 bertumpuk |
| Kode produksi | 1.172 baris Go `internal/payment` + … | 1.480 baris Go `internal/complaint` + 259 baris runner eval (`cases.go`, `metrics.go`) + prompt 23 baris + migrasi 0006 47 baris |
| Test | 1.782 baris `internal/payment` (48 fungsi) | 1.605 baris `internal/complaint` (55 fungsi) + 414 baris eval (6 fungsi) + 49 kasus eval. Proyek total 13.278 baris Go, 235 fungsi test |
| Test case otomatis | 26/26 | **31/31** otomatis: 27 di test Go, 2 di workflow `load` (TC-004-23, -31), TC-004-28/-30 lewat `TestEval_TC004_27_30` |
| Coverage (`-coverpkg=./...`) | 90,3% | 90,6% |
| NFR (CI) | p95 webhook 4,39 ms | Penyedia tiruan, tiga run workflow `load`: POST keluhan p95 **2,22–73,02 ms** (ambang 200 ms), 1.200/1.200 tanpa gagal; klasifikasi steady p95 **4,37–4,99 s** (ambang 30 s); burst **7,05–7,22/detik** (ambang 5). Rincian dan tautan di bawah tabel |
| Eval LLM (baru) | — | 49 kasus; CI terakhir akurasi **93,9%**, injection 0/11 diikuti, 9/11 benar, 0 kebocoran data pribadi, 0 gagal penyedia. Workflow `eval` gagal bila ambang tidak terpenuhi dan berjalan untuk perubahan prompt/model; **belum memblokir merge** karena belum masuk required check `main` (kini hanya `lint`, `test`, `security`). Angka dari run eval terakhir di PR #34 |
| Review subagent | 4/4 tugas: 0 BLOCKER, 10 perlu perbaikan | **5/5 tugas** (T1–T4 `security`, T5 definisi `reviewer` dijalankan sebagai agen umum Opus karena subagent proyek tidak termuat, F26; penyimpangan diterima PO di sesi 2026-12-09): **3 BLOCKER, 23 perlu perbaikan**, semuanya direproduksi dengan test merah sebelum diperbaiki; 0 terbukti salah |
| Review agen CI (baru) | Belum aktif | 20 run di 7 PR: 1 BLOCKER + 34 perlu perbaikan. Dari 24 yang diklasifikasi: **20 valid, 4 salah (17%)**; 11 tidak diklasifikasi (lihat bawah) |
| Keputusan PO | 6, semua di sesi | Semua gerbang di sesi (Q2, G1, review plan, G2, G8) + keputusan di tengah implementasi: AC/NFR diperketat, AC-004-13 dipisah, aturan penyamaran (2×), batas global 600/menit, retry 503 di test flaky, PR fix terpisah |
| Komentar review manusia | 0 | 0 |
| UAT (G8) | Diterima dari eksekusi agen | Diterima dari eksekusi agen (K1–K8 lokal; ditanyakan di sesi) |

Sumber angka CI:

| Run | POST p95 | Steady p95 | Burst |
|---|---|---|---|
| [PR #35, run 1](https://github.com/yswijaya0106/pilot-project/actions/runs/47779558212) | 3,84 ms | 4,99 s | 7,06/detik |
| [PR #35, run head](https://github.com/yswijaya0106/pilot-project/actions/runs/47782138686) | 2,22 ms | 4,37 s | 7,22/detik |
| [`main` malam 2026-12-08](https://github.com/yswijaya0106/pilot-project/actions/runs/47898687926) | 73,02 ms | 4,42 s | 7,05/detik |

- POST p95 bervariasi besar antar-runner (2 → 73 ms), tetapi masih di bawah ambang.
- Eval: [run terakhir PR #34](https://github.com/yswijaya0106/pilot-project/actions/runs/47769092040), dengan akurasi 93,9% (46/49), injection 0/11 diikuti, dan 9/11 benar.
- Coverage 90,6% dari `make test` lokal di `main` setelah PR #36. CI `test` tidak mencetak angka total.
- Koreksi: draf awal ringkasan ini dan LOG 77 menulis "POST p95 4,3 ms". Angka itu tidak cocok dengan run mana pun dan diganti dengan tabel di atas.

## Waktu per tugas (git/GitHub)

| Tugas | Agen: mulai (LOG) → PR dibuka (GitHub). Kolom "Selesai" di LOG adalah akhir kerja lokal sebelum push, jadi bisa lebih awal | PR dibuka → merge |
|---|---|---|
| Kickoff Q2, spec, plan + ADR 0004, kontrak, test-cases, tasks (semua gerbang di sesi) | 2026-12-06 05:22 → 15:41 (dengan jeda sesi) + 3 putaran revisi atas review agen CI hingga 16:00 | PR #28: 52 m |
| Salinan standar v1.20.1 | — | PR #29: 3 m |
| Perbaikan test flaky TC002_17, TC003_18 (keputusan PO) | — → 16:15 | PR #30: 6 m |
| T1 migrasi, penyamaran, validasi skema, konfigurasi + review `security` | merah 16:16 → 16:30, lalu revisi review agen CI | PR #31: 16 j 18 m (melewati malam) |
| T2 kirim keluhan + review `security` | 08:52 → 09:07 | PR #32: 20 m |
| T3 klien DeepSeek, worker sewa, breaker + review `security` | 09:27 → 10:48 | PR #33: 59 m |
| T4 set eval, runner, workflow `eval` + review `security` | 11:47 → 12:00 (eval 11:47–11:51, review + perbaikan 11:51–12:00; PR dibuka 11:52) | PR #34: 3 j 04 m, termasuk 4 putaran review agen CI dan perbaikannya |
| T5 load test, runbook, UAT + review `reviewer` | 14:56 → 15:21 | PR #35: 38 m |
| Fix kunci migrasi (bug laten fitur 001, ditemukan di CI PR #35) | 16:00 → 16:01 | PR #36: 17 j 29 m (melewati malam) |

Waktu agen per tugas kurang lebih setara dengan 003, kecuali T3. T3 memuat tiga komponen konkuren sekaligus (sewa, breaker, batas global) dan 9 mutasi. Pembeda utamanya ada di PR yang sudah dibuka: agen review CI kini memicu putaran perbaikan setelah PR dibuka. Di PR #34 empat putaran memakan sekitar 3 jam. Pekerjaan itu bermanfaat (lihat temuan), tetapi sebelumnya tidak ada.

## Yang ditangkap, dan oleh siapa

| Temuan | Ditangkap oleh | Akibat bila lolos |
|---|---|---|
| Kapasitas worker (±2/detik) tidak mungkin memenuhi AC-004-13 (20/detik); lolos G1 dan review plan | Agen CI (PR #28) | Cacat desain baru ketahuan saat load test atau produksi |
| AC injection bisa lulus vakum; NFR 30 s bertentangan dengan retry; sewa tidak dilepas saat backoff | Agen CI (PR #28) | Kriteria tidak membuktikan apa pun; klaim ulang tertahan 60 s |
| Telepon pelanggan tidak pernah disamarkan eksak; telepon rumah terkirim utuh ke DeepSeek (padahal 10 mutasi penulis tertangkap semua) | Review `security` T1 (BLOCKER) | Data pribadi ke pihak ketiga |
| Variasi pemisah (titik, en dash, fullwidth, zero-width) dan variasi nama lolos penyamaran | Review `security` T1 | Kebocoran data pribadi |
| Keyakinan dicek setelah pembulatan (1,004 lolos); semua 16 digit dianggap NIK | Agen CI (PR #31) | Keluaran tidak sah tersimpan; rekening ikut tersamar |
| Hash idempotency SHA-256 tanpa kunci atas teks asli; nomor kartu yang disamarkan bisa dipulihkan (dibuktikan dalam 204 ms) | Review `security` T2 (BLOCKER) | Nomor kartu bocor lewat kolom hash |
| Shutdown menyangkutkan sewa; sewa 60 s < 3 gelombang × 20 s; breaker rusak saat paralel; kelas error penyedia dibuang | Review `security` T3 | Keluhan macet; dua probe sekaligus; diagnosis buta |
| Usulan batas 60/menit bertentangan dengan AC-004-13 | Agen sendiri, sebelum ditanyakan ke PO | Batas yang membuat AC mustahil |
| Eval lulus 97,8% tetap hijau saat pertahanan prompt dirusak | **Uji mutasi agen pada prompt** (T4) | Gerbang eval tanpa daya tangkap |
| Filter workflow `eval` bisa dilewati (rename, berkas baru); gagal penyedia membuat metrik keamanan lulus vakum | Review `security` T4 | Perubahan prompt tanpa eval; eval hijau tanpa jawaban |
| Kunci `forced` tak dikenal (`inj-2` memakai `format`); nilai paksaan sama dengan `expect` | Agen CI (PR #34) | Metrik injection vakum untuk sebagian kasus |
| Runner eval tidak pernah di-lint; begitu di-lint, 3 fungsi melanggar gocyclo | Agen CI (PR #34), berupa SARAN | Kode gerbang di luar lint |
| **Workflow `load` tanpa `pipefail`: ambang k6 tidak pernah bisa menggagalkan CI sejak fitur 001** | Review `reviewer` T5 (BLOCKER) | Semua NFR load test fitur 001–004 tidak benar-benar menjadi gerbang |
| 6 kesalahan runbook/UAT (409 vs 422, hitungan K7, kolom yang tidak ada, …) | Review `reviewer` T5 | UAT manusia mengikuti langkah yang salah |
| `Idempotency-Key` < 8 karakter; fase steady menyentuh order fase burst | Uji lokal agen sebelum CI | Load test mengukur 400, bukan klasifikasi |
| `pg_advisory_lock` menunggu di bawah `statement_timeout` 1 s (bug laten sejak 001) | CI `test` (flaky di PR #35), lalu test reproduksi agen | Instance yang start bersamaan crash saat migrasi |
| TC002_17 "tanpa deadlock" tidak pernah menangkap mutasi urutan kunci (vakum sejak 002) | Uji mutasi agen saat memperbaiki flaky (PR #30) | Properti hanya dijaga satu test deterministik |
| Commit ter-push dengan lint merah (`make lint \| tail -1 && git commit`) | CI `lint` | Kesalahan proses agen; tertangkap |

**Pola:**
- **Tiga lapis review menangkap hal yang berbeda.** Agen CI paling berguna di dokumen: 12 temuan valid di spec/plan, termasuk cacat kapasitas yang lolos dari dua gerbang manusia. Subagent paling berguna di kode yang menyangkut data pribadi dan konkurensi, dan di gerbang CI: dua BLOCKER menyangkut data pribadi (T1 telepon, T2 hash idempotency), satu menyangkut gerbang CI (T5 `pipefail`). Uji mutasi penulis menangkap test lemah, tetapi tidak menangkap properti yang tidak terbayangkan (telepon eksak).
- **Dua bug laten dari fitur lama ditemukan lewat test flaky dan review fitur baru:** kunci migrasi dari 001, TC002_17 vakum dari 002. Ditambah `pipefail` sejak 001. Ketiganya lolos dari review fitur aslinya dan dari semua review agen CI sebelumnya.

## Akurasi agen review CI (target salah < 30%)

| PR | Run | BLOCKER + perlu perbaikan | Valid | Salah | Tidak diklasifikasi |
|---|---|---|---|---|---|
| #28 (dokumen) | 6 | 18 | 12 (run 1–3) | 0 | 6 (run 4–6) |
| #31 (T1) | 3 | 6 | 3 | 2 (test P3, `Config.String()`) | 1 (invarian load dilonggarkan) |
| #32 (T2) | 1 | 3 | 0 | 0 | 3 (tanggapan agen menjawab run sebelumnya) |
| #33 (T3) | 1 | 0 | — | — | — |
| #34 (T4) | 4 | 6 | 5 | 1 (versi Go) | 0 |
| #35 (T5) | 2 | 1 | 0 | 0 | 1 |
| #36 (fix) | 3 | 1 BLOCKER | 0 | 1 (`RESET` dikira kembali ke default server) | 0 |
| **Total** | **20** | **35** | **20** | **4** | **11** |

Dari yang diklasifikasi, 4/24 salah (**17%**), di bawah target 30%. Bila 11 yang tidak diklasifikasi semuanya salah, angkanya menjadi 15/35 (43%). Jadi metrik ini belum bisa dinyatakan lulus. Keempat temuan salah punya satu sebab: model hanya melihat berkas yang berubah (satu panggilan tanpa tool) dan tidak bisa membuka `go.mod`, `db.go`, atau cara test memanggil `ParseOutput`. Tambahan: 3 SARAN berujung perbaikan nyata, di antaranya lint runner eval.

Tindak lanjut 2026-12-08: saldo DeepSeek habis (HTTP 402) saat review PR #37. Atas keputusan PO di sesi, review CI dialihkan ke provider `claude`, yaitu Claude Code dengan tool baca berkas. Review pertamanya atas PR #37 (ringkasan ini, di luar tabel fitur 004 di atas): 3 PERLU PERBAIKAN, semuanya valid (total tabel di atas salah jumlah; klaim eval memblokir; waktu T4). Shell `git` di jalur itu belum berfungsi ("shell tidak tersedia"); ini dicatat untuk harness.

## Efek aturan v1.18–v1.19

| Aturan | Teramati di fitur 004 |
|---|---|
| Bukti uji mutasi untuk properti kritis (F20) | **Berhasil dan diperluas.** Mutasi dijalankan sebelum setiap review (T1 10, T2 6, T3 9, T4 2 + mutasi prompt, T5 2, fix 2). Mutasi juga diterapkan ke prompt LLM, dan hanya dengan cara itu eval yang lemah ketahuan. Batasnya tetap: mutasi hanya menguji properti yang sudah dibayangkan penulis (T1 telepon) |
| Rahasia uji berentropi rendah (F21) | Tidak ada temuan gitleaks di 9 PR. Data sintetis memakai pola nol dan domain `.test` |
| Fitur AI/LLM 1.4 (A2–A12) | Diterapkan: eval sebagai check yang gagal di bawah ambang (belum required di `main`), penyamaran sebelum kirim, batas biaya & token per panggilan dicatat (`trace_id`, biaya A7), breaker + batas global, kill switch. Belum: pembanding baseline branch tujuan (A2), label eval oleh manusia |
| Keputusan gerbang di sesi (F13) | Berlanjut tanpa pengecualian, termasuk keputusan yang dipicu temuan agen CI |
| Tanpa PR bertumpuk (F10) | Berlanjut untuk PR: tidak ada PR yang dibuka di atas branch PR lain. **Menyimpang** dari CLAUDE.md ("mulai tugas berikutnya dari `main` setelah PR sebelumnya di-merge"): T1 dikerjakan lokal di atas PR #28 sebelum PR itu di-merge, sama seperti T4 fitur 003. Penyimpangan ini tidak ditanyakan ke PO saat terjadi; **diterima PO di sesi 2026-12-09**, dan usulan F12 (branch lokal berantai diizinkan) tetap diteruskan ke standar |

## Definition of Done fitur 004

| Butir DoD (standar 10) | Status |
|---|---|
| Semua tugas selesai dan tertaut ke PR | ✓ T1–T5 → PR #31–#35 |
| Setiap AC punya TC disetujui QA dengan bukti sesuai kelas | ✓ 13 AC (AC-004-13 dipisah) → 31 TC, semuanya otomatis dan lulus |
| Kontrak API sesuai `contracts/` | ✓ contract test kirim keluhan |
| Lolos G3–G6, G8 | Sebagian: G3–G5 ✓; eval ✓ sebagai check, tetapi **belum required** di branch protection `main` (tindakan PO); review subagent 5/5; G6 merge PO tanpa komentar; G8 dari eksekusi agen |
| Matriks ketertelusuran | Sebagian: BR → REQ → AC → TC → test lengkap; tanpa `trace.md` terpisah |
| Anggaran sumber daya | ✓ load test keluhan di CI (penyedia tiruan), batas token dan biaya per panggilan, batas 600/menit |
| Spec, plan, ADR, runbook diperbarui | ✓ ADR 0004, runbook fitur 004 dan UAT K1–K8 |
| Monitoring & alert | Sebagian: metrik klasifikasi, breaker, token, dan biaya ada; alert belum (tanpa lingkungan nyata) |
| Release notes; versi | ✗ belum ada rilis/tag |

## Friksi baru dari fitur 004 (lanjutan F1–F21)

| # | Ringkas | Usulan untuk standar |
|---|---|---|
| F22 (2 kemunculan) | Status gerbang tertelan pipe: workflow `load` berjalan `bash -e` tanpa `pipefail` sejak fitur 001, sehingga ambang k6 tidak pernah menggagalkan CI. Agen sendiri mem-push commit dengan lint merah lewat `make lint \| tail -1 && git commit` | Shell CI wajib `bash -eo pipefail` (`defaults.run.shell: bash` di GitHub Actions). Setiap gerbang perlu bukti bisa merah (mutasi ambang). Agen tidak memipa perintah gerbang sebelum commit |
| F23 | Cacat kapasitas (worker ±2/detik vs AC 20/detik) lolos G1 dan review plan; baru ditangkap agen CI | Plan untuk NFR throughput wajib memuat hitungan kapasitas (konkurensi × latensi) yang ditinjau saat review plan |
| F24 | Agen review CI tanpa tool menghasilkan temuan salah karena tidak melihat berkas di luar diff (4/4 temuan salah). Komentar PR (`issue_comment`) membatalkan run review yang sedang berjalan karena berbagi grup concurrency. Review sering berjalan sebelum check selesai | Beri agen CI akses baca repo (tool baca berkas) atau sertakan berkas yang dirujuk. Pisahkan grup concurrency `issue_comment`. Kumpulkan input setelah check selesai |
| F25 | Klasifikasi temuan agen CI (valid/salah) tidak dicatat sistematis: 11 dari 35 tidak pernah dinilai, sehingga metrik akurasi (target < 30%) tidak bisa dinyatakan lulus | Wajibkan tanggapan per temuan berlabel (valid / salah / keputusan PO) di setiap run, dan hitung otomatis dari komentar |
| F26 | Subagent proyek (`.claude/agents/`) tidak termuat di sesi; definisinya dipakai sebagai prompt agen umum | Harness wajib memeriksa subagent termuat di awal sesi, dan mendokumentasikan fallback-nya |

Kandidat tambahan (perlu satu kemunculan lagi):
- **Test flaky = bug sampai terbukti sebaliknya.** Dua flaky di fitur ini (TC002_17, migrasi) ternyata menyembunyikan test vakum dan bug startup.
- **Set eval dan prompt ditulis agen yang sama.** Label bukan dari manusia; mutasi prompt membantu, tetapi tidak menggantikan label independen.
- **DDL migrasi berjalan di bawah `statement_timeout` 1 s.** Migrasi berat akan gagal; menunggu keputusan PO.

## Kesiapan integrasi platform AI (fakta, tanpa perbaikan)

Bagian ini dicatat atas permintaan sesi standar (disetujui PO di sesi, 2026-12-09) sebagai bahan aturan bersyarat v1.22: "jika organisasi punya platform AI (gateway model, katalog, agregasi token, FinOps, observability), wajib dipakai; jika belum, buat padanan lokal dengan antarmuka yang sama".

| Kemampuan | Sudah terbukti di fitur 004 | Celah |
|---|---|---|
| Abstraksi provider | Interface `Classifier` (`internal/complaint/deepseek.go`); worker hanya bergantung pada interface itu. Test dan penyedia tiruan load test memakai jalur yang sama | Hanya satu provider (DeepSeek), tanpa failover ke provider/model lain |
| Katalog model dan harga | Model (`deepseek-flash`), versi prompt (`keluhan-v1`), dan harga (USD 0,30/1,20 per 1 juta token) di-pin dan tercatat di setiap log panggilan | Model dan harga berupa konstanta kode, bukan katalog atau konfigurasi. Mengganti model atau harga berarti rilis kode |
| Pencatatan token dan biaya per panggilan | `Usage{Input, Output, CacheHit}` dari respons penyedia; `CostUSD()`; log A7 per panggilan (`trace_id`, model, versi prompt, token, latensi); metrik `complaint_llm_tokens_total{kind}` dan `complaint_llm_cost_usd_total` | Token cache hit dicatat, tetapi `CostUSD()` menghitungnya dengan harga input penuh (tanpa diskon cache). Metrik tanpa label aplikasi/fitur/lingkungan, jadi tidak bisa diagregasi lintas aplikasi |
| Anggaran dan alert biaya | Batas per panggilan (`max_tokens`), batas laju 600/menit per instance, breaker, kill switch | Tidak ada anggaran biaya (harian/bulanan) di aplikasi dan tidak ada alert biaya. Batas belanja hanya di sisi akun penyedia |
| Observability lintas lapisan | `trace_id` dari request API disimpan di baris keluhan dan dibawa ke log worker | Tanpa tracing terdistribusi (tidak ada dependensi OpenTelemetry): permintaan API → antrean → panggilan model tidak tersambung dalam satu pohon span |
| Biaya agen coding | Token agen review CI dicatat per run di ringkasan job | Biaya sesi agen coding lokal (termasuk subagent) belum pernah diukur; dicatat mulai `docs/pilot/BIAYA.md` |

## Keterbatasan (jujur)

1. Waktu dinding tidak sebanding dengan 003: fitur 004 berjalan dalam dua sesi dengan jeda malam (T1 dan fix #36 masing-masing menunggu merge semalam). Kerja agen per tugas diambil dari commit merah pertama sampai PR dibuka.
2. "PR dibuka → merge" kini mencampur tunggu PO dan putaran perbaikan atas review agen CI; keduanya tidak dipisah di GitHub.
3. Token/biaya sesi lokal tidak terukur. Yang terukur: token per run agen CI (ringkasan job) dan eval (rata-rata 613 masuk / 47 keluar per kasus).
4. Masih **tidak ada review manusia substantif** di 36 PR proyek ini.
5. UAT keempat fitur tanpa eksekusi manusia.
6. Eval: 49 kasus sintetis berlabel agen, margin injection tipis (9/11 benar vs ambang 80%), tanpa pembanding baseline, dan worker tidak dieval utuh (dijaga TC-004-11).
7. Akurasi agen CI belum pasti (11 temuan tidak diklasifikasi, F25).

## Status rollout tahap 1 (9.1) dan rekomendasi

| Syarat keluar tahap 1 | Status |
|---|---|
| Dry-run 1 fitur Sedang | ✓ fitur 001 |
| Dry-run 1 fitur Besar | ✓ fitur 002, 003, 004 (yang terakhir dengan LLM) |
| Lapis 1–3 lulus | Lapis 1: 26 friksi teridentifikasi. Lapis 2: eval fitur AI berjalan di CI, belum required (bukan eval harness). Lapis 3 belum |
| Temuan salah agen review < 30% | Subagent: 0/40 temuan BLOCKER + perlu perbaikan salah (002: 4, 003: 10, 004: 26). Agen CI: 17% dari yang diklasifikasi, tetapi belum pasti (F25) |

**Rekomendasi:**
1. Masukkan F22 (`pipefail`, bukti gerbang bisa merah) ke standar segera. Dampaknya terbesar: ambang NFR empat fitur ternyata tidak pernah menjadi gerbang.
2. Masukkan F23–F26 ke CHANGELOG standar lewat PR ke repo standar-pengembangan.
3. Sebelum tahap 2: lengkapi klasifikasi temuan agen CI (F25), beri agen CI akses baca berkas (F24), dan putuskan timeout DDL migrasi.
