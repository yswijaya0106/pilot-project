# Constitution pilot-order

Nilai bertanda *(baseline awal, perlu konfirmasi)* adalah usulan untuk mulai menguji (standar 1.2) dan direvisi dari hasil ukur.

1. Test-first: tidak ada kode implementasi sebelum test-nya ada dan gagal.
2. Kontrak dulu: perubahan API dimulai dari `specs/NNN/contracts/` (OpenAPI) dan disetujui tech lead.
3. Keamanan: tidak ada secret di kode; input divalidasi di batas HTTP; OWASP Top 10 dicek di review.
4. NFR: p95 latency ≤ 200 ms untuk endpoint baca dan ≤ 500 ms untuk checkout *(baseline awal)*; diff coverage PR ≥ 80% (coverage total tidak boleh turun).
5. Observability: setiap endpoint punya access log terstruktur, metrik latency/error, dan `trace_id`.
6. Mobile: tidak berlaku (backend API saja).
7. Kesederhanaan (KISS/YAGNI): monolit modular; tidak menambah dependency/abstraksi tanpa alasan tertulis di plan.md; ikuti pola lokal dan prinsip 1.1 standar.
8. API gateway: tidak berlaku untuk pilot (layanan tunggal).
9. Integritas test: test tidak dihapus, di-skip, atau dilonggarkan untuk membuat pipeline hijau tanpa persetujuan reviewer manusia.
10. Efisiensi: memori steady-state ≤ 128 MB (≤ 60% limit 256 MB); CPU ≤ 70% limit pada 200 request/detik; startup ≤ 5 s; koneksi DB per instance ≤ 10; setiap panggilan keluar punya timeout; tidak ada cache/antrean tanpa batas *(baseline awal)*.
11. Pembayaran: setiap operasi yang mengubah order atau pembayaran menerima idempotency key; status pembayaran dari penyedia hanya dipercaya setelah tanda tangan webhook terverifikasi.
12. Fitur AI/LLM (standar 1.4): ambang eval ditetapkan per fitur di spec; data pelanggan disamarkan sebelum dikirim ke penyedia model.
