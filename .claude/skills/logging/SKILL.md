---
name: logging
description: Pola logging proyek. Pakai saat menambah atau mengubah log, error handling, middleware, atau consumer.
---

Ikuti standar 1.3 (L1–L10). Ringkas:
- Logger dari paket `internal/platform/logging`, diambil dari context: `logging.From(ctx)`. Jangan membuat logger baru atau memakai `fmt.Println`/`log.Printf`.
- Pesan teks tetap, nilai di field: `log.InfoContext(ctx, "order created", "order_id", id)`.
- Error dicatat sekali di handler/consumer: `log.ErrorContext(ctx, "create order failed", "error.code", code, "error", err)`. Lapisan dalam: `return fmt.Errorf("reserve stock: %w", err)`.
- Tanpa log di loop per item; pakai metrik atau satu ringkasan setelah loop.
- Tipe yang memuat data pribadi (email, telepon, alamat) mengimplementasikan `slog.LogValuer` dan mengembalikan nilai tersamar.
- Dilarang di log: password, OTP, token, header Authorization/cookie, nomor kartu, tanda tangan webhook, body request pembayaran.

Pola:
```go
// internal/platform/logging: dipasang sekali di main
h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel, ReplaceAttr: redact})
base := slog.New(h).With("service.name", cfg.Name, "service.version", version, "deployment.environment", cfg.Env)
// middleware: logger per request membawa trace_id/span_id, disimpan di context; satu access log per request (L10)
```

Sebelum selesai: jalankan `make lint` dan test redaksi; tunjukkan satu contoh baris log JSON di deskripsi PR bila menambah event baru.
