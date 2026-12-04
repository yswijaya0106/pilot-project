# Ringkasan pilot — fitur 001 Katalog & stok (tingkat Sedang)

Rollout tahap 1 standar v1.14 (9.1): dry-run fitur Sedang selesai pada 2026-12-04. Data dari `docs/pilot/LOG.md`, riwayat PR, dan git. Token/biaya **tidak terukur** (lihat Keterbatasan).

## Hasil utama

| | Nilai |
|---|---|
| Waktu total (kickoff → PR terakhir di-merge) | 1 jam 49 menit (09:20–11:09 WIB) |
| PR | 8 (1 fondasi, 2 dokumen, 5 tugas implementasi); 1 di antaranya ter-merge ke branch yang salah (F10) |
| Kode | 1.087 baris Go produksi · 1.397 baris test · 77 baris helper test · 24 baris SQL |
| Test | 54 fungsi test; 19/19 test case otomatis (18 Go + 1 k6); setiap PR implementasi diawali commit test merah |
| Coverage | 89,7% lintas paket (target constitution ≥ 80%) |
| NFR | Load test CI: 200 rps × 60 s, p95 daftar 0,93 ms, detail 0,46 ms (ambang 200 ms), 0 gagal; RSS 22 MB (anggaran 128 MB) |
| Integritas test | 0 test dihapus/di-skip/dilonggarkan; 2 test lama diubah karena perilaku berubah, dijelaskan di PR #6 |
| Temuan oleh reviewer manusia | **0 komentar review di 8 PR** (lihat Keterbatasan) |

## Waktu per fase dan gerbang

| Fase / tugas | Kerja agen | Tunggu gerbang (PR dibuka → merge) |
|---|---|---|
| Kickoff + pertanyaan blocking (11.0) | 10 menit (termasuk menunggu jawaban PO) | — |
| Fase 0 fondasi (PR #1) | 4 menit | 4 menit |
| Spec, plan, kontrak (PR #2 → #3) | 2 menit | G1: 3 menit; PR #3: 7 menit |
| Test-cases + tasks (fase 4) | 1 menit | Plan + G2: 1 menit (satu putaran) |
| T1 walking skeleton (PR #4) | 3 menit + 1 menit perbaikan G5 | 4 menit |
| T2 middleware (PR #5) | 8 menit | 1 menit |
| T3 platform DB (PR #6) | 7 menit | 9 menit |
| T4 modul katalog (PR #7) | 5 menit | 5 menit (+1 pengingat) |
| T5 load test + runbook (PR #8) | 3 menit | 34 menit (termasuk UAT) |

Kerja agen ±44 menit; sisanya (±65 menit) menunggu gerbang manusia. Untuk tim satu orang, **gerbang manusia adalah jalur kritis**, bukan pembuatan kode.

Beban template (metrik 9): spec 59 baris, plan 86 baris, test-cases 19 TC; waktu pengisian oleh agen ≤ 2 menit per artefak, jauh di bawah sinyal bahaya (Sedang > 1 jam). Waktu review PO untuk artefak itu tidak tercatat terpisah.

## Yang ditangkap gerbang otomatis dan kebiasaan standar

| Temuan | Ditangkap oleh | Kapan |
|---|---|---|
| 6 kerentanan standard library Go 1.27.1 (crash server HTTP/1, HTTP/2) | G5 govulncheck di CI | PR #4, sebelum merge |
| Redaksi log menyensor field aman dan meloloskan `x_api_key` | Test baru (test-first) | T1 |
| Route template hilang di access log (salinan request ServeMux) | Baca ulang kode + TC-001-14 | T2 |
| Test shutdown flaky 3/30 (koneksi baru tanpa request menahan Shutdown) | Uji ulang 30× sebelum PR | T3 |
| Coverage turun ke 76,6% | Pengukuran coverage | T3 |
| Kontrak OpenAPI tidak valid sejak PR #2 | Contract test (kin-openapi) | T4 |
| Test TC-001-9 lolos terhadap stub kosong | Menjalankan test merah sebelum commit | T4 |
| Implementasi bertentangan dengan test yang sudah di-commit | Test | T4 |
| 9 temuan golangci-lint (noctx, sloglint, errcheck, kompleksitas) | G3 lint | T1, T3, T4 |
| Jam log ditulis tanpa `date` | Pemeriksaan agen sendiri | Langkah 10–11 |

## Definition of Done fitur 001

| Butir DoD (standar 10) | Status |
|---|---|
| Semua tugas selesai dan tertaut ke PR | ✓ T1–T5 → PR #4–#8 |
| Setiap AC punya TC disetujui QA dengan bukti sesuai kelas | ✓ 11 AC → 19 TC, semua otomatis dan lulus |
| Kontrak API sesuai `contracts/` | ✓ contract test |
| Lolos G3–G6, G8 bila berlaku | Sebagian: G3–G5 ✓; G6 hanya merge PO tanpa komentar review; G8 (UAT) dinyatakan selesai oleh PO tanpa catatan hasil |
| Matriks ketertelusuran lengkap | Sebagian: BR → REQ → AC → TC → test lengkap di spec/test-cases; `trace.md` terpisah tidak dibuat |
| Anggaran sumber daya terpenuhi | ✓ load test CI, memori, goroutine |
| Spec, plan, ADR, runbook diperbarui | ✓; ADR 0001 masih berstatus "Diusulkan" |
| Monitoring & alert aktif | Sebagian: metrik ada; alert belum (tidak ada lingkungan nyata) |
| Release notes; versi dinaikkan | ✗ belum ada rilis/tag (tidak ada lingkungan rilis di pilot) |

## Friksi standar (15) — kandidat log evaluasi 12.20

| # | Ringkas | Usulan |
|---|---|---|
| F1 | Tim satu orang tidak bisa memenuhi "≥ 1 reviewer selain penulis"; GitHub melarang approve PR sendiri | Ketentuan tim satu orang di 12.14 |
| F2 | Template agen review CI hanya GitLab | Template GitHub Actions setara 12.10 |
| F3 | Template `CLAUDE.md` mengasumsikan perintah sudah ada | Catatan proyek baru di 12.1 |
| F4 | CI fase 0 tanpa kode | Contoh di 11.1 |
| F5 | Sumber versi Claude Code yang di-pin tidak ditetapkan | Sebut sumbernya (versi lulus eval 9.1) |
| F6 | Repo publik tidak dibahas | Butir repo publik di 8 |
| F7 | Plan menunggu G1 menambah putaran | Spec + draf plan dalam satu PR untuk Sedang |
| F8 | Template tanpa tempat pekerjaan pendukung (walking skeleton) | Baris "Pekerjaan pendukung" di 12.4 |
| F9 | `[NEEDS CLARIFICATION]` vs default non-blocking ambigu di G1 | Bedakan `[NEEDS CLARIFICATION]` dan `[DEFAULT]` |
| F10 | PR bertumpuk ter-merge ke base lama | Aturan PR bertumpuk di 6.1 |
| F11 | PO meminta agen merge di tim satu orang | Penjelasan larangan merge di 12.14 dan template `CLAUDE.md` |
| F12 | 1 PR per tugas berurutan membuat agen menganggur | Izinkan branch lokal berantai, PR dibuka setelah PR sebelumnya merge |
| F13 | Keputusan di PR tidak dijawab; terulang walau berupa checkbox | Tegakkan otomatis (check CI gagal bila checkbox keputusan kosong) |
| F14 | Metode pengukuran coverage tidak ditetapkan (76,6% vs 88,5%) | Tetapkan metode lintas paket dan alat diff coverage |
| F15 | Kontrak OpenAPI tidak divalidasi otomatis sejak fase 3 | OpenAPI lint di CI sejak kontrak pertama |

## Keterbatasan pengukuran (jujur)

1. **Token dan biaya tidak terukur.** Agen tidak punya akses ke angka penggunaan; `/cost` tidak dicatat per tugas. Metrik "biaya per tugas yang diterima" (9.1) belum bisa dihitung.
2. **Satu agen memainkan hampir semua peran teknis.** Tidak ada developer, QA, atau reviewer manusia terpisah; PO menyetujui tanpa komentar review. Rework rate PR agen = 0 **bukan** bukti kualitas, karena review manusia substantif tidak terjadi.
3. **Subagent `reviewer` dan agen review CI tidak pernah dijalankan.** G6 di pilot ini praktis hanya merge PO. Akurasi agen review (4.1, kalibrasi 2 minggu) belum terukur.
4. **UAT tanpa catatan hasil.** PO menyatakan selesai; hasil U1–U5 yang tercatat berasal dari eksekusi agen.
5. **Lapis 2–3 evaluasi 9.1 (eval kickoff 8 brief, PR cacat tanam) belum dijalankan.** Pilot baru menguji lapis 1 (konsistensi lewat friksi) dan sebagian lapis 4 (satu fitur).
6. **Satu fitur, satu orang, satu hari.** Hasil menunjukkan arah, bukan signifikansi (9.1 catatan jujur).

## Status rollout tahap 1 (9.1)

| Syarat keluar tahap 1 | Status |
|---|---|
| Dry-run 1 fitur Sedang | ✓ selesai (fitur 001) |
| Dry-run 1 fitur Besar | Belum (fitur 002 checkout) |
| Lapis 1–3 lulus | Lapis 1 menghasilkan 15 friksi; lapis 2–3 belum |
| Waktu pengisian template dinilai wajar oleh tim | Agen: ✓; penilaian PO belum diminta |
| Temuan salah agen review < 30% | Belum terukur (agen review CI nonaktif) |

**Keputusan sementara:** lanjut ke fitur 002 (Besar), sambil memutuskan apakah 15 friksi diterapkan ke standar sekarang (v1.15) atau setelah fitur 002.
