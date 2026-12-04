package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
)

var hex32 = regexp.MustCompile(`^[0-9a-f]{32}$`)

type harness struct {
	logs *bytes.Buffer
	reg  *prometheus.Registry
	h    http.Handler
}

func newHarness(t *testing.T, timeout time.Duration) harness {
	t.Helper()
	logs := &bytes.Buffer{}
	reg := prometheus.NewRegistry()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/products/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "missing" {
			WriteError(w, r, apperr.New(apperr.ProductNotFound, "produk tidak ditemukan"))
			return
		}
		WriteJSON(w, http.StatusOK, map[string]string{"id": r.PathValue("id")})
	})
	mux.HandleFunc("GET /panic", func(http.ResponseWriter, *http.Request) { panic("boom") })
	mux.HandleFunc("GET /fail", func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, r, errors.New("db: connection refused at 10.0.0.5"))
	})
	mux.HandleFunc("GET /slow", func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		WriteError(w, r, r.Context().Err())
	})
	logger := slog.New(slog.NewJSONHandler(logs, nil))
	return harness{logs: logs, reg: reg, h: Chain(mux, Options{Logger: logger, Timeout: timeout, Registry: reg})}
}

func (hs harness) do(method, target string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	return rec
}

func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("baris log bukan JSON: %q", line)
		}
		out = append(out, m)
	}
	return out
}

func accessLogs(lines []map[string]any) []map[string]any {
	var out []map[string]any
	for _, l := range lines {
		if l["msg"] == "http request" {
			out = append(out, l)
		}
	}
	return out
}

// TC-001-14 (AC-001-10): tepat satu access log per request dengan field wajib dan route template.
func TestTC001_14_OneAccessLogPerRequest(t *testing.T) {
	cases := []struct {
		target string
		status int
	}{
		{"/v1/products/abc", http.StatusOK},
		{"/v1/products/missing", http.StatusNotFound},
	}
	for _, c := range cases {
		hs := newHarness(t, time.Second)
		rec := hs.do(http.MethodGet, c.target, nil)
		if rec.Code != c.status {
			t.Fatalf("%s: status = %d, want %d", c.target, rec.Code, c.status)
		}
		al := accessLogs(logLines(t, hs.logs))
		if len(al) != 1 {
			t.Fatalf("%s: %d access log, want 1", c.target, len(al))
		}
		l := al[0]
		if l["http.method"] != "GET" || l["http.route"] != "/v1/products/{id}" || l["http.status_code"] != float64(c.status) {
			t.Errorf("%s: field access log salah: %v", c.target, l)
		}
		if _, ok := l["duration_ms"].(float64); !ok {
			t.Errorf("%s: duration_ms tidak ada atau bukan angka: %v", c.target, l["duration_ms"])
		}
		if tid, _ := l["trace_id"].(string); !hex32.MatchString(tid) {
			t.Errorf("%s: trace_id = %q, want 32 hex", c.target, tid)
		}
	}
}

// TC-001-15 (AC-001-10): trace_id mengikuti traceparent yang valid; header rusak menghasilkan trace baru.
func TestTC001_15_TraceparentPropagation(t *testing.T) {
	hs := newHarness(t, time.Second)
	hs.do(http.MethodGet, "/v1/products/abc", map[string]string{"traceparent": "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"})
	hs.do(http.MethodGet, "/v1/products/abc", map[string]string{"traceparent": "rusak"})

	al := accessLogs(logLines(t, hs.logs))
	if len(al) != 2 {
		t.Fatalf("%d access log, want 2", len(al))
	}
	if al[0]["trace_id"] != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Errorf("trace_id = %v, want dari header", al[0]["trace_id"])
	}
	tid, _ := al[1]["trace_id"].(string)
	if !hex32.MatchString(tid) || tid == "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Errorf("header rusak: trace_id = %q, want trace baru 32 hex", tid)
	}
}

func TestUnmatchedRouteIsLoggedWithoutRawPath(t *testing.T) {
	hs := newHarness(t, time.Second)
	rec := hs.do(http.MethodGet, "/tidak/ada/rahasia-di-path", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	al := accessLogs(logLines(t, hs.logs))
	if len(al) != 1 || al[0]["http.route"] != "unmatched" {
		t.Fatalf("access log = %v, want satu baris dengan http.route=unmatched", al)
	}
}

// TC-001-19 (AC-001-10): panic menjadi 500 INTERNAL, tepat satu log ERROR berisi stack, server tetap melayani.
func TestTC001_19_PanicRecovered(t *testing.T) {
	hs := newHarness(t, time.Second)
	rec := hs.do(http.MethodGet, "/panic", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	assertErrorBody(t, rec, "INTERNAL")

	var errs []map[string]any
	for _, l := range logLines(t, hs.logs) {
		if l["level"] == "ERROR" {
			errs = append(errs, l)
		}
	}
	if len(errs) != 1 {
		t.Fatalf("%d log ERROR, want 1", len(errs))
	}
	if s, _ := errs[0]["error.stack"].(string); !strings.Contains(s, "goroutine") {
		t.Errorf("error.stack tidak berisi stack trace: %v", errs[0]["error.stack"])
	}
	if rec2 := hs.do(http.MethodGet, "/v1/products/abc", nil); rec2.Code != http.StatusOK {
		t.Fatalf("request setelah panic = %d, want 200", rec2.Code)
	}
}

func TestWriteError_InternalHidesDetailAndLogsOnce(t *testing.T) {
	hs := newHarness(t, time.Second)
	rec := hs.do(http.MethodGet, "/fail", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Fatalf("detail internal bocor ke klien: %s", rec.Body.String())
	}
	assertErrorBody(t, rec, "INTERNAL")
	n := 0
	for _, l := range logLines(t, hs.logs) {
		if l["level"] == "ERROR" {
			n++
			if l["trace_id"] == nil {
				t.Errorf("log ERROR tanpa trace_id: %v", l)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d log ERROR, want 1 (standar 1.3 L6)", n)
	}
}

func TestTimeoutCancelsRequestContext(t *testing.T) {
	hs := newHarness(t, 50*time.Millisecond)
	start := time.Now()
	rec := hs.do(http.MethodGet, "/slow", nil)
	if time.Since(start) > time.Second {
		t.Fatalf("request tidak dibatalkan oleh timeout")
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}

func TestMetricsRecordedPerRoute(t *testing.T) {
	hs := newHarness(t, time.Second)
	hs.do(http.MethodGet, "/v1/products/abc", nil)
	hs.do(http.MethodGet, "/v1/products/missing", nil)
	n, err := testutil.GatherAndCount(hs.reg, "http_request_duration_seconds")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("seri metrik = %d, want 2 (route sama, status 200 dan 404)", n)
	}
}

func TestWriteJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, http.StatusCreated, map[string]int{"n": 1})
	if rec.Code != http.StatusCreated || rec.Header().Get("Content-Type") != "application/json" || strings.TrimSpace(rec.Body.String()) != `{"n":1}` {
		t.Fatalf("WriteJSON: %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
}

func TestTraceFromWithoutMiddleware(t *testing.T) {
	if (TraceFrom(context.Background()) != Trace{}) {
		t.Fatal("TraceFrom(ctx kosong) bukan Trace kosong")
	}
}

func assertErrorBody(t *testing.T, rec *httptest.ResponseRecorder, code string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error.Code != code || body.Error.Message == "" {
		t.Fatalf("body error = %q, want code %s dengan pesan", rec.Body.String(), code)
	}
}
