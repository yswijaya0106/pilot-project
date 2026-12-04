# pilot-order

Ikuti docs/STANDAR-INTI.md dan .specify/memory/constitution.md.
Dokumen lengkap (template, detail) di docs/STANDAR-PENGEMBANGAN-APLIKASI.md — buka bagian yang dibutuhkan saja.
Profil tim (standar 12.14): Minimal — satu developer + PO yang sama. Aturan profil 2: perubahan yang menyentuh pembayaran, data pribadi, atau kontrak API publik mengikuti profil Penuh untuk G5 dan review.

## Platform
- Git hosting: GitHub  ·  Istilah: PR = Pull Request
- Branch terlindungi: main  ·  Branch kerja: feat/NNN-..., fix/NNN-...
- Repo publik: tidak ada secret, data pribadi asli, atau nama organisasi nyata di commit, issue, maupun PR.

## Stack
- Bahasa/framework: Go (versi di go.mod), net/http standard library, PostgreSQL 17
- Akses DB: pgx v5 (pool `pgxpool`), migrasi SQL di `migrations/`
- Logging: `log/slog` JSON lewat paket `internal/platform/logging` (standar 1.3, skill `logging`)

## Perintah
Dibuat di tugas walking skeleton fitur 001; sebelum itu belum ada kode.
- Build: `make build`
- Test semua: `make test`  ·  Test satu paket: `go test ./internal/<paket>/...`
- Lint & format: `make lint` (gofmt, go vet, golangci-lint)
- Jalankan lokal: `make run` (butuh PostgreSQL lokal; lihat `.env.example`)

## Struktur
- `cmd/api/` — entrypoint HTTP
- `internal/<modul>/` — satu modul per domain (catalog, cart, order, payment, ...); domain tidak mengimpor `internal/platform` HTTP/DB secara langsung
- `internal/platform/` — logging, config, db, http middleware
- `migrations/` — SQL expand → migrate → contract
- `specs/` — spec per fitur; baca spec.md + plan.md sebelum mengerjakan tugas
- `docs/pilot/LOG.md` — log pengukuran pilot; tambahkan baris setiap langkah selesai

## Model (standar 4.2)
- Reasoning: Opus — spec, arsitektur, plan, review pembayaran/data pribadi
- Engineering: Sonnet — implementasi tugas terencana, test
- Lightweight: Haiku — eksplorasi, ringkasan

## Konvensi
- Error dibungkus dengan konteks (`fmt.Errorf("...: %w", err)`) dan dicatat sekali di handler; kode error standar di `internal/platform/apperr`.
- Respons API JSON; error `{"error":{"code":"...","message":"..."}}`; daftar dipaginasi keyset.
- Logging (standar 1.3): `log/slog` lewat paket `internal/platform/logging`, JSON ke stdout, logger dari context, tanpa data pribadi/secret; detail di skill `logging`.
- Test ditulis sebelum implementasi; nama test memuat ID AC/TC.
- Efisiensi (standar 1.2): tutup resource, timeout di setiap panggilan keluar, tanpa N+1, tanpa cache/antrean tanpa batas, pakai pool yang ada.
- Pool DB: maks 10 per instance (baseline awal, perlu konfirmasi) · Timeout HTTP keluar: connect 2 s / total 5 s

## Alur kerja
- Tugas non-trivial: jelajahi → buat rencana → tunggu persetujuan → kode → test → commit.
- Tunjukkan output test sebagai bukti sebelum menyatakan selesai.
- Satu tugas = satu branch `feat/NNN-...` = satu PR kecil.
- PR selalu ke `main`, tidak bertumpuk di atas branch PR lain; mulai tugas berikutnya dari `main` setelah PR sebelumnya di-merge (pelajaran pilot F10).
- Sinkronkan branch kerja dengan branch tujuan PR (`main`):
    - Belum di-push: `git fetch` lalu `git rebase origin/main`.
    - Sudah di-push: `git fetch` lalu `git merge origin/main`. Jangan rebase.
- Keputusan gerbang (G1, plan, G2, G8, penyimpangan dari dokumen yang disetujui) ditanyakan langsung ke PO di sesi; jawabannya dicatat di PR/spec. Checkbox PR tidak dihitung (standar 3, v1.17).
- Tingkat Besar: jalankan review subagent `reviewer`/`security` sebelum PR; setiap temuan diperbaiki dengan test reproduksi lebih dulu (standar G6, v1.17).
- Setelah langkah selesai, catat langkah dan hasilnya di `docs/pilot/LOG.md`; waktu diambil dari timestamp git/GitHub, bukan ditulis dari ingatan (standar 9, v1.17).
- Properti kritis (urutan kunci, idempotensi, otorisasi, timeout → 503, transisi uang/stok): PR memuat bukti uji mutasi (rusak implementasi sementara → test merah; catat mutasi dan test penangkapnya); test konkurensi membuktikan setiap cabang balapan benar-benar terjadi (standar 7.2, v1.18).

## Dilarang
- Commit secret/credential (secret uji: berentropi rendah atau dibangkitkan saat test, mis. `strings.Repeat("x", 40)`, bukan string yang menyerupai kunci; standar 8, v1.18); mengubah file di luar cakupan tugas
- Merge ke main, deploy, atau mengakses lingkungan produksi
- Menonaktifkan atau melewati test, kecuali karantina yang disetujui manusia dengan tiket, pemilik, dan tenggat
