## Ringkasan
Spec: specs/NNN-... · Tugas: T<n> · AC: AC-NNN-<n> · Tingkat: <Kecil|Sedang|Besar> · Profil tim: Minimal (pembayaran/data pribadi: Penuh untuk G5 & review)

## Bukti
- [ ] Output test (tempel atau link CI)
- [ ] Contoh baris log JSON bila menambah event log baru

## Checklist
- [ ] Sesuai acceptance criteria & kontrak
- [ ] Sederhana dan sesuai pola lokal (KISS/YAGNI, tanpa abstraksi/duplikasi baru yang tidak perlu)
- [ ] Test lama tidak dihapus/di-skip/dilonggarkan, atau perubahannya dijelaskan di sini
- [ ] Diff coverage memenuhi target; test case (`TC`) terkait tercantum
- [ ] Efisiensi (1.2): resource ditutup, timeout di panggilan keluar, tanpa N+1 atau struktur tanpa batas; `EXPLAIN` untuk query baru di tabel besar
- [ ] Logging (1.3): logger standar proyek, field wajib + `trace_id`, error dicatat sekali, tanpa log di loop, tanpa data pribadi/secret
- [ ] Fitur AI/LLM (1.4): eval lulus dan tidak regresi, prompt/model di-pin, output divalidasi (atau tidak ada fitur AI)
- [ ] Test ditulis sebelum implementasi
- [ ] Tidak ada secret / data pelanggan asli
- [ ] Dependency baru/naik versi: alasan tertulis + approval tech lead (atau tidak ada)
- [ ] Diff ≤ 400 baris, atau sudah dipecah / justifikasi ditulis di deskripsi PR
- [ ] Spec/plan/ADR/runbook diperbarui bila perlu
- [ ] Sudah direview subagent reviewer (dan security bila menyentuh pembayaran/data pribadi); lampirkan temuan & tindak lanjut
- [ ] Langkah ini dicatat di `docs/pilot/LOG.md`
- [ ] Penulis PR memahami dan bisa menjelaskan seluruh perubahan
