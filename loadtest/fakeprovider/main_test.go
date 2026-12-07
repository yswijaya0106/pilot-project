package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yswijaya0106/pilot-project/internal/complaint"
)

// Penyedia tiruan load test (TC-004-23, TC-004-31) harus kompatibel dengan klien produksi: dipanggil lewat
// complaint.NewDeepSeek dan keluarannya lolos validasi skema, agar load test mengukur jalur yang sama dengan produksi.
func TestTC004_31_FakeProviderCompatibleWithClient(t *testing.T) {
	srv := httptest.NewServer(handler(10 * time.Millisecond))
	defer srv.Close()
	key := strings.Repeat("k", 32)
	comp, err := complaint.NewDeepSeek(srv.URL+"/chat/completions", key, 5*time.Second).Classify(context.Background(), "Paket belum sampai.")
	if err != nil {
		t.Fatal(err)
	}
	r, err := complaint.ParseOutput(comp.Content)
	if err != nil {
		t.Fatalf("keluaran tiruan tidak lolos skema: %v (%q)", err, comp.Content)
	}
	if st, _ := complaint.Decide(r, complaint.Customer{}); st != complaint.StatusClassified {
		t.Fatalf("status %s, ingin CLASSIFIED", st)
	}
	if comp.Usage.Input == 0 || comp.Usage.Output == 0 {
		t.Fatalf("usage kosong: %+v", comp.Usage)
	}
}

func TestFakeProviderRejectsMissingKey(t *testing.T) {
	srv := httptest.NewServer(handler(0))
	defer srv.Close()
	res, err := http.Post(srv.URL+"/chat/completions", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d, ingin 401", res.StatusCode)
	}
}
