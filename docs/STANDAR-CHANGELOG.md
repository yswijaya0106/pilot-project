# Riwayat versi & log evaluasi: Standar Pengembangan Aplikasi Berbasis AI Agent

Pendamping `STANDAR-PENGEMBANGAN-APLIKASI.md`. File ini tidak perlu dimuat agen; dibuka saat ingin tahu kapan dan mengapa sebuah aturan berubah.

## Riwayat versi

| Versi | Tanggal | Ringkasan perubahan |
|---|---|---|
| 1.20.1 | 2026-12-06 | Editorial, tanpa aturan baru: `STANDAR-INTI.md` dibatasi ≤ 180 baris (aturan baru di inti menggantikan atau meringkas aturan lain); riwayat versi lengkap dan tabel log evaluasi (12.20) dipindah ke `CHANGELOG.md`; 1.4 dan 1.5 diberi status baseline, belum divalidasi pilot |
| 1.20 | 2026-12-06 | Database & SQL (1.5): sepuluh aturan D1–D10 (query berparameter dan hak akun DB minimal, integritas di skema dan tipe data, desain index, perhitungan di DB, data besar dan laporan, batch dan backfill, konkurensi dan isolation level, partisi dan retensi, observasi query, test dengan volume realistis); baris di 9.1 (PR cacat tanam SQL injection), 11.0, `plan.md` (12.4), checklist PR (12.9), dan 12.20 |
| 1.19 | 2026-12-04 | Fitur AI/LLM dengan RAG (1.4): eval retrieval dipisah dari eval jawaban dan aturan LLM-as-judge (A2), parameter generasi ikut di-pin (A3), moderasi konten (A4), kutipan sumber diverifikasi otomatis (A5), eval ulang sampel trafik produksi (A7), aturan baru A11 (parameter RAG di-pin; ganti embedding/chunking = indeks ulang + eval penuh) dan A12 (urutan prompt → few-shot → RAG → fine-tune); baris di 7.2, 11.0, `plan.md` (12.4), checklist PR (12.9), dan 12.20 |
| 1.18 | 2026-12-04 | Hasil pilot fitur Besar kedua (003, diukur terhadap v1.17; total 21 friksi; 12.20): bukti uji mutasi manual untuk properti kritis, lapis pengaman kedua diuji terpisah, dan test konkurensi membuktikan setiap cabang balapan (7.2); secret uji berentropi rendah dan secret scan lokal sebelum commit (8) |
| 1.17 | 2026-12-04 | Hasil pilot rollout tahap 1 (dry-run fitur Sedang dan Besar, 19 friksi; 12.20): keputusan gerbang ditanyakan di kanal interaktif, checkbox PR tidak dihitung (3); review subagent konteks bersih wajib untuk tingkat Besar di semua profil (G6, 12.14); ketentuan tim satu orang dan merge tetap tindakan manusia (12.14); `[DEFAULT]` untuk butir non-blocking (G1, 11.0, 12.3); kontrak OpenAPI divalidasi otomatis sejak fase 3 (G2, 7.2); parameter runtime test integrasi sama dengan produksi dan metode coverage lintas paket (7.2); aturan PR bertumpuk (6.1); repo publik dan identitas bot untuk agen lokal (8); metrik waktu otomatis dari git/Git hosting (9); pola agen review GitHub (12.10); pekerjaan pendukung di plan (12.4); CI fase 0 bersyarat (11.1) |
| 1.16 | 2026-12-04 | Parameter harness (4.6.1): pengaturan dengan nilai awal (konteks, ukuran tugas, otonomi, batas run, model, tool, umpan balik, orkestrasi, status multi-sesi, isolasi), indikator benar/efektif/efisien beserta target, dan tabel gejala → penyebab → tindakan; bagian Parameter di template `HARNESS.md` (12.24) |
| 1.15 | 2026-12-04 | Harness agen (4.6): peta komponen harness, delapan aturan H1–H8 (harness sebagai kode, versi harness, eval setiap perubahan, umpan balik mesin sebelum instruksi, konteks stabil, hak minimal per peran, override pribadi tidak melonggarkan, harness bisa diamati), dan aturan tugas multi-sesi (progress file, ritual awal sesi, satu tugas per sesi, commit checkpoint, status maju hanya dengan bukti, lingkungan siap pakai); template `progress.md` (12.23) dan `.claude/HARNESS.md` (12.24); baris di tabel 4, struktur repo (6), metrik harness (9), checklist PR (12.9), dan `CLAUDE.md` (12.1) |
| 1.14 | 2026-12-04 | Aplikasi dengan fitur AI/LLM (1.4): sepuluh aturan A1–A10 (kontrak fitur, eval sebagai test, prompt/model sebagai kode, guardrail input/output, data & privasi, observability, biaya, ketahanan, agen di dalam produk) beserta baris eval di 7.2, G4, bank pertanyaan 11.0, bagian Fitur AI di `plan.md` (12.4), dan checklist PR (12.9); kapan memakai agen, mode latar belakang untuk tugas Kecil, dan aturan berhenti (4.5); prompt caching dan Batch API (4.3); metrik beban template, agen latar belakang, dan fitur AI (9) |
| 1.13 | 2026-12-03 | Standar logging (1.3): sepuluh aturan wajib L1–L10 (JSON ke stdout, satu library per bahasa, field wajib, korelasi trace, arti level, error dicatat sekali, redaksi data pribadi, hemat volume, audit trail terpisah, access log), library standar per bahasa (Go `log/slog`; logrus hanya untuk repo lama), daftar data terlarang di log, dan pembuktiannya; template skill logging (12.21); butir logging di checklist PR (12.9) dan `CLAUDE.md` (12.1). Peta kode (graf kode) opsional dan netral tool (4.4) dengan dua implementasi referensi, satu per proyek: Graphify (peta & eksplorasi) dan code-review-graph (review PR & dampak); sepuluh aturan hasil validasi praktis (parsing lokal, konfigurasi manual tanpa installer, hanya tool MCP baca, hasil build tidak di-commit, penyesuaian per bahasa, graf tidak dipakai untuk PR Kecil); navigasi hemat token (4.3), peta awal repo existing (11.0, 11.2), dampak perubahan di plan (12.4), input agen review (4.1), metrik struktur kode (9), MCP lokal (5, 12.6), guardrail tool analisis kode (8), rujukan ADR dari kode (12.12), template skill graf kode (12.22), hasil validasi (12.20) |
| 1.12.1 | 2026-12-02 | Penyelarasan tanpa aturan baru: definisi dan ambang tunggal "rework PR agen" (> 30%), dibedakan dari DORA deployment rework rate (9, 9.1); bukti DoD untuk `Kandidat-Auto` (eksekusi manual sementara atau status ditunda) (10); jendela tindak lanjut audit "3 audit atau 1 kuartal" (12.15); `needs` job test di 12.10 diberi `optional: true` sebagai pengaman |
| 1.12 | 2026-12-02 | Rencana rollout tiga tahap (validasi dengan dry-run template, adopsi terkendali lintas jenis proyek, tata kelola organisasi) di 9.1; log evaluasi standar berisi semua temuan review v1.9 dan v1.10 beserta putusan dan lokasi penerapannya (12.20) |
| 1.11 | 2026-12-02 | Tindak lanjut uji konsep v1.10: run E2E "healed" dihitung belum lulus (G4, G8, 7.5); `Auto-E2E` ditulis setelah kontrak dan alur UI stabil (fase 5); sebaran PR > 10 file atau lintas modul butuh justifikasi (P5, 4.1, fase 4); 12.10 tidak lagi menjalankan pipeline ganda untuk push ke branch yang punya MR terbuka; eval cepat (smoke eval) untuk perubahan kecil (9.1); checklist minimum hotfix (6.1); reset data staging per suite E2E (7.2); masa kalibrasi agen review 2 minggu (4.1); metrik waktu tunggu QA/PO (9); aplikasi lama tanpa locator stabil mulai dari `Kandidat-Auto` (11.2) |
| 1.10 | 2026-12-02 | Tindak lanjut evaluasi eksternal v1.9: DoD tidak lagi mewajibkan semua AC diuji otomatis (sesuai kelas 7.4); tiga jenis nilai anggaran (wajib, baseline awal, hasil ukur) dan ukuran pool dari pengukuran (1.2); baris transaksi & idempotensi serta observability & korelasi (1.2); model routing berbasis profil logis (4.2); pemisahan lingkungan build/test, review AI, dan approval manusia, plus PR dari fork tanpa secret (4.1, 8); DORA lima metrik (9); evaluasi agen dan validasi standar lima lapis (9.1); batas self-healing (7.5); ukuran PR mengecualikan kode generated (4.1); profil memperhitungkan risiko, bukan hanya ukuran tim (12.14) |
| 1.9 | 2026-12-02 | Kickoff proyek baru dengan Claude (11.0): dari link standar + konteks aplikasi ke daftar pertanyaan blocking atau paket usulan, strategi implementasi, dan checklist, plus bank pertanyaan; efisiensi sumber daya (1.2): anggaran per service, aturan memori/leak, CPU, database & connection pool, jaringan, storage, microservice, dan pembuktiannya (load/soak test, metrik); constitution prinsip 10; hemat token (4.3); rantai ID diawali `BR` (BRD) dan REQ wajib menyebut sumbernya; generasi test case manual & automatable dari AC (7.4); otomasi E2E agentic netral tool dengan kebijakan self-healing dan triase (7.5); implementasi referensi Katalon (12.17, 12.19); template test case (12.16) dan `/test-cases` (12.18); RACI, G2/G4/G6/G7/G8, DoD, MCP, guardrail, metrik, checklist PR, audit, dan profil tim disesuaikan |
| 1.8.1 | 2026-12-02 | Editorial, tanpa aturan baru: checklist PR (12.9) memuat butir ukuran PR > 400 baris dan review subagent sesuai profil tim; panjang `STANDAR-INTI.md` disesuaikan (±120 baris) |
| 1.8 | 2026-12-02 | Profil tim Minimal/Standar/Penuh (12.14) dan audit sampel per sprint (12.15); G1 dan Definition of Ready mensyaratkan setiap AC bisa diturunkan menjadi test case (diverifikasi QA); agen review menandai PR > 400 baris tanpa justifikasi (4.1, 12.11); penomoran constitution diurutkan; bagian 4 dan 12 dinyatakan sebagai implementasi referensi Claude Code + tinjauan kompatibilitas per kuartal; rujukan silang karantina vs larangan skip (8); metrik rework rate dan hasil audit (9) |
| 1.7 | 2026-12-02 | Pemilihan model sesuai beban kerja (4.2): Opus untuk pekerjaan berat/berisiko, Sonnet untuk implementasi, Haiku untuk pekerjaan ringan; mekanisme `opusplan`, model per subagent, `CLAUDE_CODE_SUBAGENT_MODEL`, dan routing otomatis agen CI per risiko PR; metrik biaya per model |
| 1.6 | 2026-12-02 | Prinsip rekayasa kode (1.1): clean code, KISS, YAGNI, DRY (rule of three), SOLID, prinsip desain & arsitektur, design pattern, enterprise pattern, refactoring, kebiasaan buruk agen (mengacu roadmap.sh Software Design & Architecture); peran QA di RACI; G8 menjadi QA & UAT; integritas test (agen dilarang melemahkan test); mutu unit test, diff coverage, mutation testing, tingkatan pipeline test, data & matriks perangkat, pelaporan test (7.2) |
| 1.5 | 2026-12-02 | Tingkat perubahan Kecil/Sedang/Besar (2.1); ringkasan wajib `STANDAR-INTI.md` untuk agen; ketertelusuran REQ → AC → tugas → test → PR dan proses perubahan requirement (2.2); gerbang UAT (G8); desain detail (LLD), threat model, dan klasifikasi data di `plan.md`; strategi test per jenis dan kebijakan test flaky (7.2); insiden & postmortem (7.3, 12.13); branch, versi, dan rilis (6.1); guardrail rantai pasok, retensi transkrip, dan audit (8); sintaks permission terbaru + contoh hook `PreToolUse`; template ADR (12.12) |
| 1.4 | 2026-12-02 | Agen review PR otomatis di CI (4.1, template 12.10–12.11): pemicu PR dan komentar, satu thread review per commit, menilai balasan penulis; gate G4 "tanpa regresi" untuk proyek existing; guardrail input tak tepercaya (prompt injection) dan agen CI di bagian 8; RACI dan metrik review bot; tahap B adopsi boleh mendahului tahap A dengan gate tanpa regresi; subagent reviewer read-only |
| 1.3 | 2026-12-01 | Sinkronisasi branch kerja: rebase hanya untuk branch yang belum di-push, merge untuk yang sudah; acuan sinkronisasi = branch tujuan PR; daftar file `.env` wajib dilengkapi per proyek; contoh penamaan netral |
| 1.2 | 2026-12-01 | Pengecualian karantina test di `CLAUDE.md`; target crash-free users dan ANR di constitution; `git merge` tidak lagi diblokir, sinkronisasi branch kerja lewat rebase (diperjelas di 1.3); riwayat versi; perbaikan pola `.env` dan anchor |
| 1.1 | 2026-12-01 | Platform netral GitHub/GitLab; padanan rilis mobile (7.1); adopsi proyek existing (11.2); larangan merge ditegakkan lewat protected branch; perbaikan tampilan daftar |
| 1.0 | 2026-12-01 | Versi awal |

## Log evaluasi standar (12.20)

| Versi dinilai | Temuan | Putusan | Diterapkan di |
|---|---|---|---|
| 1.9 | P1.1 Nama model terikat versi | Diterima | 4.2 profil logis + pemetaan per proyek |
| 1.9 | P1.2 Angka anggaran terkesan universal; pool dari jumlah core | Diterima | 1.2 tiga jenis nilai; pool dari pengukuran |
| 1.9 | P1.3 DoD mewajibkan semua AC diuji otomatis | Diterima | 10 DoD, 2.2 |
| 1.9 | P1.4 Isolasi eksekusi kode PR dari review AI | Diterima | 4.1 Isolasi, 8 Agen di CI |
| 1.9 | P1.5 Belum ada evaluasi agen | Diterima | 9.1 |
| 1.9 | P2.1 DORA lima metrik | Diterima | 9 |
| 1.9 | P2.2 Ukuran PR tidak hanya jumlah baris | Diterima | 4.1 (generated/lockfile dikecualikan; diff kecil berisiko tetap review berat) |
| 1.9 | P2.3 Batas self-healing | Diterima | 7.5 |
| 1.9 | P2.4 Idempotency & keamanan transaksi | Diterima | 1.2 Transaksi & idempotensi |
| 1.9 | P2.5 Observability & korelasi antarservice | Diterima | 1.2 Observability & korelasi |
| 1.9 | P2.6 Profil berbasis risiko, bukan hanya ukuran tim | Diterima | 12.14 |
| 1.9 | AI Engineering Control Plane | Ditolak | Komponennya sudah ada: konteks (4), orkestrasi (4.2), kebijakan (8), evaluasi (9.1); lapisan bernama baru tanpa aturan baru bertentangan dengan YAGNI |
| 1.9 | Strategi adopsi 3 tahap dan benchmark 20 tugas | Diterima | 9.1 lapis 4 + rencana rollout |
| 1.10 | Definisi "healed" ambigu | Diterima | G4, G8, 7.5 |
| 1.10 | `Auto-E2E` ditulis sebelum UI stabil | Diterima | Fase 5, 7.4 |
| 1.10 | Sebaran PR ke banyak file | Diterima | P5, 4.1, fase 4 |
| 1.10 | Pipeline ganda di 12.10 | Diterima | 12.10 workflow rules |
| 1.10 | Eval terlalu berat untuk perubahan kecil | Diterima | 9.1 smoke eval |
| 1.10 | Risiko lapangan: bottleneck QA/PO, data staging, noise agen review, hotfix, UI lama | Diterima | 9 metrik, 7.2, 4.1 kalibrasi, 6.1, 11.2 |
| 1.10 | Dry-run template, uji injection/tampering, kalibrasi 2 minggu | Diterima | 9.1 rencana rollout tahap 1 |
| 1.10 | Review fatigue fitur Besar/profil Penuh | Dipantau | Tanpa aturan baru; artefak ringkas (4.3), profil berbasis risiko, survei tim (9); dinilai ulang setelah pilot |
| 1.12 | Ambang rework PR agen tidak seragam dengan 9.1 | Diterima | 9, 9.1 |
| 1.12 | DoD untuk `Kandidat-Auto` belum jelas | Diterima | 10 |
| 1.12 | Jendela "3 audit" terlalu lama untuk profil Minimal | Diterima | 12.15 |
| 1.12 | `needs` di 12.10 bisa gagal bila job test tidak dibuat | Tidak terjadi (job test selalu ada di pipeline MR); tetap diberi `optional: true` sebagai pengaman | 12.10 |
| 1.13 | Graf kode: satu tool atau dua? (validasi praktis Graphify 0.9.125 dan code-review-graph 2.4.0 pada repo Go ±650 file, jaringan diblokir) | Diterima: satu tool per proyek, dua implementasi referensi | 4.4 tabel pilihan |
| 1.13 | Kedua tool berjalan penuh tanpa jaringan; analisis dampak `config.Load` menemukan ketujuh pemanggil yang ditemukan grep (Graphify juga menemukan test dalam package yang sama yang terlewat grep) | Diterima | 4.4 aturan 4; graf tetap penunjuk (aturan 2) |
| 1.13 | `extract --code-only` tidak menghasilkan `GRAPH_REPORT.md`; perlu `cluster-only` | Diterima | 4.4 tabel, 12.22 |
| 1.13 | Nama ambigu (`Load`, `Run`) memerlukan simbol berkualifikasi; query teks bebas Graphify kurang relevan | Diterima | 4.4 aturan 3, 12.22 |
| 1.13 | `code-review-graph install` mengubah 12 file (`CLAUDE.md`, `settings.json`, `.mcp.json`, skill, 4 git hook) | Diterima | 4.4 aturan 5 |
| 1.13 | MCP code-review-graph punya 5 tool tulis; MCP Graphify punya tool PR | Diterima | 4.4 aturan 6, 12.6 |
| 1.13 | Ukuran hasil build ±35 MB (Graphify) dan ±350 MB (code-review-graph) | Diterima | 4.4 aturan 7 |
| 1.13 | Go sudah menolak import melingkar; god nodes didominasi helper test | Diterima | 4.4 aturan 9 |
| 1.13 | Diff 3 baris menghasilkan ±11.700 token konteks graf dan skor risiko 0,55 untuk perubahan tanpa efek | Diterima | 4.4 aturan 1 dan 10; skor risiko bukan gate (4.1) |
| 1.13 | Log query `~/.cache/graphify-queries.log` tidak ditemukan di 0.9.125 | Aturan retensi khusus dihapus; transkrip & retensi umum (8) tetap berlaku | 4.4 |
| 1.13 | Efektivitas: kapan agen tidak dipakai dan mode otonom belum diatur (temuan METR hanya tercantum di sumber) | Diterima | 4.5, 9 |
| 1.13 | Efisiensi biaya: Batch API dan prompt caching di luar agen CI belum diatur | Diterima | 4.3, 1.4 A8 |
| 1.13 | Overhead template belum diukur | Diterima | 9 Beban template |
| 1.13 | Aplikasi yang memuat fitur LLM belum diatur | Diterima | 1.4, 7.2, G4, 11.0, 12.4, 12.9 |
| 1.13 | Pilot (rollout tahap 1) belum dijalankan | Terbuka | 9.1 tahap 1; dijalankan tim |
| 1.17 | Pilot rollout tahap 1 dijalankan (github.com/yswijaya0106/pilot-project, 2026-12-04): dry-run fitur Sedang (001) dan Besar (002), 15 PR, 50 test case otomatis | Diterima; keputusan 9.1 = revisi sebelum tahap 2 | 9.1 tahap 1 |
| 1.17 | F13: keputusan di PR (checkbox, tabel) tidak pernah dijawab; keputusan di sesi selalu dijawab | Diterima | 3, 12.9, 12.14 aturan 6 |
| 1.17 | F17: review subagent konteks bersih menemukan 4 masalah (deadlock, timeout → 500, data pribadi tanpa `no-store`, test pemindai log lemah) yang lolos test-first, uji konkurensi, dan review penulis | Diterima | G6, 12.9, 12.14 |
| 1.17 | F1, F11: tim satu orang tidak bisa approve PR sendiri; PO meminta agen merge | Diterima | 12.14 aturan 5, 12.1 |
| 1.17 | F9, F7: `[NEEDS CLARIFICATION]` vs default non-blocking ambigu; plan menunggu G1 menambah putaran | Diterima: `[DEFAULT]`; spec + draf plan boleh satu PR bila plan tidak di-merge sebelum G1 | G1, 11.0, 12.3 |
| 1.17 | F15: kontrak OpenAPI tidak valid lolos 3 gerbang | Diterima | G2, 7.2 |
| 1.17 | F16, F14: parameter runtime test berbeda dari produksi; metode coverage tidak ditetapkan (76,6% vs 88,5%) | Diterima | 7.2 |
| 1.17 | F10, F12: PR bertumpuk ter-merge ke base lama; agen menganggur menunggu merge | Diterima | 6.1 |
| 1.17 | F6, F18, F5: repo publik; agen menulis ke GitHub dengan identitas PO; sumber versi Claude Code yang di-pin | Diterima | 8 |
| 1.17 | F19: log waktu tulisan agen salah di 5 baris | Diterima | 9 |
| 1.17 | F2, F3, F4, F8: template agen review hanya GitLab; template `CLAUDE.md` dan CI untuk proyek baru; pekerjaan pendukung di plan | Diterima | 12.10, 12.1, 11.1, 12.4 |
| 1.18 | Pilot fitur 003 (Besar) diukur terhadap v1.17: 6/6 keputusan gerbang dijawab di sesi, review subagent di 4/4 tugas kode menemukan 10 masalah perlu perbaikan (0 salah), tanpa PR bertumpuk walau satu PR tertunda 2 j 25 m | Aturan 1.17 dipertahankan | 3, G6, 6.1, 9 |
| 1.18 | F20: test properti kritis (urutan kunci, `lock_timeout`, kunci order) lolos walau implementasinya dirusak; test balapan job/webhook lolos secara vakum (satu pihak selalu menang) | Diterima | 7.2 |
| 1.18 | F21: secret uji sintetis yang menyerupai kunci baru tertangkap secret scan CI setelah push; riwayat PR disusun ulang | Diterima | 8 |
| 1.19 | Masukan materi belajar LLM (RAG, evaluasi, guardrail, LLMOps) dibandingkan dengan 1.4: parameter RAG, eval retrieval, kalibrasi LLM-as-judge, verifikasi kutipan, drift produksi, dan kapan fine-tuning belum diatur | Diterima | 1.4 |
| 1.20 | Prinsip database & SQL tersebar di 1.2 dan belum mencakup query berparameter (SQL injection), integritas skema dan tipe data, desain index, laporan di atas data besar, batch, isolation level, partisi, dan observasi query | Diterima | 1.5 |
