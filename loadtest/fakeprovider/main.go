// Penyedia tiruan DeepSeek untuk load test fitur 004 (TC-004-23, TC-004-31). Hanya dev/test: layanan menerima
// DEEPSEEK_API_URL hanya di APP_ENV dev/test dan host loopback. Menjawab setiap permintaan dengan klasifikasi sah
// setelah jeda tetap (FAKE_LATENCY, bawaan 500 ms = penyedia sehat menurut TC-004-31).
//
// Jalankan: FAKE_ADDR=127.0.0.1:9090 FAKE_LATENCY=500ms go run ./loadtest/fakeprovider
package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"
)

// Keluaran sah menurut skema produksi; ringkasan tanpa data pribadi.
const content = `{"kategori":"PENGIRIMAN","prioritas":"NORMAL","keyakinan":0.9,"ringkasan":"Paket belum sampai, minta dicek."}`

func handler(latency time.Duration) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			http.Error(w, "kunci wajib", http.StatusUnauthorized)
			return
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 1<<20))
		select {
		case <-time.After(latency):
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": content}, "finish_reason": "stop"}},
			"usage":   map[string]int{"prompt_tokens": 600, "completion_tokens": 45},
		})
	})
	return mux
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx := context.Background()
	if err := run(ctx, log); err != nil {
		log.ErrorContext(ctx, "fake provider failed", "error.message", err.Error())
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
	latency := 500 * time.Millisecond
	if v := os.Getenv("FAKE_LATENCY"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return err
		}
		latency = d
	}
	addr := os.Getenv("FAKE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:9090"
	}
	srv := &http.Server{Addr: addr, Handler: handler(latency), ReadHeaderTimeout: 5 * time.Second}
	log.InfoContext(ctx, "fake provider listening", "addr", addr, "latency", latency.String())
	return srv.ListenAndServe()
}
