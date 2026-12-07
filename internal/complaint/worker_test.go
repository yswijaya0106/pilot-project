package complaint_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/complaint"
	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

// fakeLLM adalah penyedia tiruan berformat DeepSeek Chat Completions; reply menentukan respons per permintaan.
type fakeLLM struct {
	mu     sync.Mutex
	bodies []map[string]any
	auth   []string
	calls  atomic.Int32
	reply  func(n int, user string) (status int, content, finish string)
	srv    *httptest.Server
}

func newFake(t *testing.T, reply func(n int, user string) (int, string, string)) *fakeLLM {
	f := &fakeLLM{reply: reply}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var b map[string]any
		_ = json.Unmarshal(raw, &b)
		user := ""
		if msgs, ok := b["messages"].([]any); ok && len(msgs) == 2 {
			user, _ = msgs[1].(map[string]any)["content"].(string)
		}
		f.mu.Lock()
		f.bodies = append(f.bodies, b)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		n := int(f.calls.Add(1))
		status, content, finish := f.reply(n, user)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":   "deepseek-flash",
			"choices": []any{map[string]any{"message": map[string]any{"content": content}, "finish_reason": finish}},
			"usage":   map[string]any{"prompt_tokens": 130, "completion_tokens": 36, "prompt_cache_hit_tokens": 100},
		})
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func okReply(conf float64, summary string) func(int, string) (int, string, string) {
	return func(int, string) (int, string, string) {
		return 200, fmt.Sprintf(`{"kategori":"PENGIRIMAN","prioritas":"TINGGI","keyakinan":%v,"ringkasan":%q}`, conf, summary), "stop"
	}
}

const testKey = "kunci-uji-berentropi-rendah-xxxxxxxxxxxx"

func (e env) worker(t *testing.T, f *fakeLLM, buf *bytes.Buffer) *complaint.Worker {
	t.Helper()
	opts := complaint.WorkerOptions{Interval: time.Hour, Batch: 10, Parallel: 4, RatePerMinute: 600}
	w := complaint.NewWorker(e.pool, complaint.NewDeepSeek(f.srv.URL, testKey, 2*time.Second), prometheus.NewRegistry(), opts)
	if buf != nil {
		log, _ := logging.New(buf, "info", "pilot-order", "test", "test")
		w.SetLogger(log)
	}
	return w
}

func (e env) complaintRow(t *testing.T, id string) (status, category, reason string, summary *string, attempts int) {
	t.Helper()
	err := e.pool.QueryRow(context.Background(), `SELECT status, coalesce(category, ''), coalesce(triage_reason, ''), summary, attempts
		FROM complaints WHERE id = $1`, id).Scan(&status, &category, &reason, &summary, &attempts)
	if err != nil {
		t.Fatal(err)
	}
	return
}

func (e env) newComplaint(t *testing.T, p placed, key, text string) string {
	t.Helper()
	rec := e.submit(p, key, text)
	var c struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || rec.Code != 202 {
		t.Fatalf("kirim: %d %s", rec.Code, rec.Body.String())
	}
	return c.ID
}

func (e env) dueNow(t *testing.T) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), "UPDATE complaints SET next_attempt_at = now() - interval '1 second' WHERE status = 'RECEIVED'"); err != nil {
		t.Fatal(err)
	}
}

// TC-004-7 (AC-004-4): klasifikasi berhasil → CLASSIFIED + hasil + model/prompt_version + riwayat.
func TestTC004_7_ClassifySuccess(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	id := e.newComplaint(t, p, "cmp-w-0001", msg)
	f := newFake(t, okReply(0.9, "paket terlambat lima hari"))
	st, err := e.worker(t, f, nil).RunOnce(context.Background())
	if err != nil || st.Classified != 1 {
		t.Fatalf("RunOnce = %+v, %v", st, err)
	}
	status, cat, _, sum, _ := e.complaintRow(t, id)
	if status != "CLASSIFIED" || cat != "PENGIRIMAN" || sum == nil || *sum != "paket terlambat lima hari" {
		t.Fatalf("keluhan: %s %s %v", status, cat, sum)
	}
	if n := e.count(t, `SELECT count(*) FROM complaints WHERE id = $1 AND model = 'deepseek-flash' AND prompt_version = $2 AND lease_token IS NULL`, id, complaint.PromptVersion); n != 1 {
		t.Fatal("model/prompt_version tidak tersimpan atau sewa tidak dilepas")
	}
	if n := e.count(t, `SELECT count(*) FROM complaint_status_history WHERE complaint_id = $1 AND from_status = 'RECEIVED' AND to_status = 'CLASSIFIED'`, id); n != 1 {
		t.Fatal("riwayat CLASSIFIED tidak ada")
	}
}

// TC-004-10 (AC-004-5): ringkasan berisi data pribadi → PERLU_TRIASE (PII_IN_OUTPUT), ringkasan tidak tersimpan.
func TestTC004_10_PIIInSummary(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	ids := []string{e.newComplaint(t, p, "cmp-w-0001", msg), e.newComplaint(t, p, "cmp-w-0002", msg+" (2)")}
	for i, sum := range []string{"hubungi budi.uji@example.test", "Budi kecewa paket telat"} {
		f := newFake(t, okReply(0.95, sum))
		if _, err := e.worker(t, f, nil).RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		status, cat, reason, s, _ := e.complaintRow(t, ids[i])
		if status != "PERLU_TRIASE" || reason != "PII_IN_OUTPUT" || cat != "" || s != nil {
			t.Errorf("ringkasan %q: %s %s %q %v", sum, status, reason, cat, s)
		}
	}
}

// TC-004-11 (AC-004-6, bagian kirim): body ke penyedia tanpa data pribadi/ID order; parameter generasi di-pin (A3).
func TestTC004_11_RequestToProvider(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	e.newComplaint(t, p, "cmp-w-0001", "Saya Budi Uji, email budi.uji@example.test, telp +6281200000001, di Jl. Contoh No. 1, Jakarta. Kartu 4111 1111 1111 1111. Paket rusak.")
	f := newFake(t, okReply(0.9, "paket rusak"))
	if _, err := e.worker(t, f, nil).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(f.bodies[0])
	s := string(raw)
	for _, leak := range []string{"Budi", "budi.uji", "6281200000001", "Contoh No", "4111", p.OrderID} {
		if strings.Contains(s, leak) {
			t.Errorf("permintaan ke penyedia memuat %q", leak)
		}
	}
	b := f.bodies[0]
	if b["model"] != "deepseek-flash" || b["max_tokens"] != float64(400) || b["temperature"] != float64(0) ||
		b["response_format"].(map[string]any)["type"] != "json_object" || b["thinking"].(map[string]any)["type"] != "disabled" {
		t.Errorf("parameter generasi tidak sesuai yang di-pin: %s", s)
	}
	if f.auth[0] != "Bearer "+testKey {
		t.Error("header Authorization tidak dikirim")
	}
}

// TC-004-13 (AC-004-7): 503 lalu 200 → dijadwalkan ulang (+10 s, sewa dilepas), lalu CLASSIFIED.
func TestTC004_13_TransientThenSuccess(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	id := e.newComplaint(t, p, "cmp-w-0001", msg)
	f := newFake(t, func(n int, _ string) (int, string, string) {
		if n == 1 {
			return 503, "", ""
		}
		return okReply(0.9, "paket terlambat")(n, "")
	})
	w := e.worker(t, f, nil)
	if _, err := w.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	status, _, _, _, attempts := e.complaintRow(t, id)
	if status != "RECEIVED" || attempts != 1 {
		t.Fatalf("setelah 503: %s attempts %d", status, attempts)
	}
	if n := e.count(t, `SELECT count(*) FROM complaints WHERE id = $1 AND lease_token IS NULL AND lease_until IS NULL
		AND next_attempt_at BETWEEN now() + interval '8 seconds' AND now() + interval '12 seconds'`, id); n != 1 {
		t.Fatal("tidak dijadwalkan +10 s atau sewa tidak dilepas")
	}
	if st, _ := w.RunOnce(context.Background()); st.Classified != 0 {
		t.Fatal("diproses sebelum backoff habis")
	}
	e.dueNow(t)
	if _, err := w.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status, _, _, _, _ := e.complaintRow(t, id); status != "CLASSIFIED" {
		t.Fatalf("setelah backoff: %s", status)
	}
}

// TC-004-14 (AC-004-7): gagal 3 kali (503, konten spasi, finish_reason length) → PERLU_TRIASE (PROVIDER_FAILED).
func TestTC004_14_ThreeFailures(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	id := e.newComplaint(t, p, "cmp-w-0001", msg)
	f := newFake(t, func(n int, _ string) (int, string, string) {
		switch n {
		case 1:
			return 503, "", ""
		case 2:
			return 200, "   ", "stop" // JSON mode DeepSeek: konten non-JSON diganti spasi
		default:
			return 200, `{"kategori":"PENGIRI`, "length"
		}
	})
	w := e.worker(t, f, nil)
	for i := range 3 {
		if _, err := w.RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		if i < 2 {
			if status, _, _, _, _ := e.complaintRow(t, id); status != "RECEIVED" {
				t.Fatalf("percobaan %d: %s", i+1, status)
			}
			e.dueNow(t)
		}
	}
	status, _, reason, _, attempts := e.complaintRow(t, id)
	if status != "PERLU_TRIASE" || reason != "PROVIDER_FAILED" || attempts != 3 {
		t.Fatalf("setelah 3 gagal: %s %s attempts %d", status, reason, attempts)
	}
}

// TC-004-9 (bagian worker): keluaran tidak valid (bukan JSON tapi tidak kosong) → triase INVALID_OUTPUT tanpa retry.
func TestWorkerInvalidOutputNoRetry(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	id := e.newComplaint(t, p, "cmp-w-0001", msg)
	f := newFake(t, func(int, string) (int, string, string) {
		return 200, `{"kategori":"PENIPUAN","prioritas":"TINGGI","keyakinan":0.9,"ringkasan":"x"}`, "stop"
	})
	if _, err := e.worker(t, f, nil).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status, _, reason, _, attempts := e.complaintRow(t, id); status != "PERLU_TRIASE" || reason != "INVALID_OUTPUT" || attempts != 1 {
		t.Fatalf("%s %s attempts %d", status, reason, attempts)
	}
}

// TC-004-17 (AC-004-8): dua worker bersamaan, 20 keluhan → setiap keluhan tepat 1 panggilan dan 1 transisi.
func TestTC004_17_TwoWorkersExactlyOnce(t *testing.T) {
	e := newEnv(t)
	var perText sync.Map
	f := newFake(t, func(_ int, user string) (int, string, string) {
		v, _ := perText.LoadOrStore(user, new(atomic.Int32))
		v.(*atomic.Int32).Add(1)
		time.Sleep(20 * time.Millisecond)
		return okReply(0.9, "ringkas")(0, "")
	})
	for i := range 4 {
		p := e.placeOrder(t, fmt.Sprintf("P-%d", i))
		for j := range 5 {
			e.newComplaint(t, p, fmt.Sprintf("cmp-%d-%04d", i, j), fmt.Sprintf("keluhan unik nomor %d-%d tentang paket", i, j))
		}
	}
	w1, w2 := e.worker(t, f, nil), e.worker(t, f, nil)
	var wg sync.WaitGroup
	for _, w := range []*complaint.Worker{w1, w2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := w.RunOnce(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := e.count(t, "SELECT count(*) FROM complaints WHERE status = 'CLASSIFIED'"); n != 20 {
		t.Fatalf("CLASSIFIED = %d", n)
	}
	if n := e.count(t, "SELECT count(*) FROM complaint_status_history WHERE to_status = 'CLASSIFIED'"); n != 20 {
		t.Fatalf("transisi = %d", n)
	}
	perText.Range(func(k, v any) bool {
		if c := v.(*atomic.Int32).Load(); c != 1 {
			t.Errorf("keluhan dipanggil %d kali", c)
		}
		return true
	})
	if f.calls.Load() != 20 {
		t.Fatalf("panggilan = %d", f.calls.Load())
	}
}

// TC-004-18 (AC-004-8): sewa A kedaluwarsa saat A tertahan di panggilan model; B mengklaim ulang dan juga tertahan.
// A selesai lebih dulu: tulisannya harus DITOLAK (sewa sudah milik B) walau status masih RECEIVED; hasil akhir milik
// B. Tepat 1 transisi, 2 panggilan. (Penjaga status saja tidak cukup: tanpa cek sewa, hasil basi A yang menang.)
func TestTC004_18_LeaseExpiry(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	id := e.newComplaint(t, p, "cmp-w-0001", msg)
	releaseA, releaseB := make(chan struct{}), make(chan struct{})
	enteredA, enteredB := make(chan struct{}, 1), make(chan struct{}, 1)
	f := newFake(t, func(n int, _ string) (int, string, string) {
		if n == 1 {
			enteredA <- struct{}{}
			<-releaseA
			return okReply(0.9, "hasil A")(n, "")
		}
		enteredB <- struct{}{}
		<-releaseB
		return okReply(0.8, "hasil B")(n, "")
	})
	var onceA, onceB sync.Once
	unblockA := func() { onceA.Do(func() { close(releaseA) }) }
	unblockB := func() { onceB.Do(func() { close(releaseB) }) }
	t.Cleanup(unblockA) // berjalan sebelum server tiruan ditutup: test yang gagal tidak menggantung
	t.Cleanup(unblockB)
	var bufA bytes.Buffer
	wA, wB := e.worker(t, f, &bufA), e.worker(t, f, nil)
	doneA, doneB := make(chan struct{}), make(chan struct{})
	go func() { _, _ = wA.RunOnce(context.Background()); close(doneA) }()
	waitOrFail(t, enteredA, "worker A tidak memanggil model")
	if _, err := e.pool.Exec(context.Background(), "UPDATE complaints SET lease_until = now() - interval '1 second' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = wB.RunOnce(context.Background()); close(doneB) }()
	waitOrFail(t, enteredB, "worker B tidak mengklaim ulang setelah sewa kedaluwarsa")
	unblockA()
	waitOrFail(t, doneA, "worker A tidak selesai")
	unblockB()
	waitOrFail(t, doneB, "worker B tidak selesai")
	status, _, _, sum, _ := e.complaintRow(t, id)
	if status != "CLASSIFIED" || sum == nil || *sum != "hasil B" {
		t.Fatalf("hasil akhir: %s %v (tulisan A yang sewanya hilang tidak boleh menang)", status, sum)
	}
	if n := e.count(t, "SELECT count(*) FROM complaint_status_history WHERE complaint_id = $1 AND to_status = 'CLASSIFIED'", id); n != 1 {
		t.Fatalf("transisi = %d", n)
	}
	if f.calls.Load() != 2 || !strings.Contains(bufA.String(), "lease lost") {
		t.Fatalf("panggilan %d; log A: %s", f.calls.Load(), bufA.String())
	}
}

// TC-004-20 (AC-004-11): satu baris log per klasifikasi dengan metadata A7; tanpa teks/prompt/respons/data pribadi.
func TestTC004_20_LogPerClassification(t *testing.T) {
	e := newEnv(t)
	p := e.placeOrder(t, "P-1")
	e.newComplaint(t, p, "cmp-w-0001", "Budi Uji kecewa, paket rahasia-unik-xyz rusak berat")
	e.newComplaint(t, p, "cmp-w-0002", "Kedua: paket lain rahasia-unik-abc juga rusak sekali")
	f := newFake(t, func(n int, _ string) (int, string, string) {
		if n == 1 {
			return 503, "", ""
		}
		return okReply(0.9, "paket rusak")(n, "")
	})
	var buf bytes.Buffer
	w := e.worker(t, f, &buf)
	if _, err := w.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	lines := logLines(buf.String(), "complaint classified")
	if len(lines) != 2 {
		t.Fatalf("baris log klasifikasi = %d:\n%s", len(lines), buf.String())
	}
	for _, m := range lines {
		for _, k := range []string{"complaint_id", "trace_id", "model", "prompt_version", "tokens_in", "tokens_out", "tokens_cache_hit", "latency_ms", "finish_reason", "result", "cost_usd"} {
			if _, ok := m[k]; !ok {
				t.Errorf("field %s tidak ada: %v", k, m)
			}
		}
	}
	for _, leak := range []string{"rahasia-unik", "Budi", "kategori", testKey} {
		if strings.Contains(buf.String(), leak) {
			t.Errorf("log memuat %q", leak)
		}
	}
}

// TC-004-21 (AC-004-11): redirect lintas host tidak diikuti; header kunci tidak terkirim ke host lain.
func TestTC004_21_NoRedirect(t *testing.T) {
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked.Store(true)
		}
		w.WriteHeader(200)
	}))
	defer other.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/chat", http.StatusFound)
	}))
	defer redirect.Close()
	_, err := complaint.NewDeepSeek(redirect.URL, testKey, time.Second).Classify(context.Background(), "teks")
	if err == nil || leaked.Load() {
		t.Fatalf("redirect diikuti (err %v, kunci bocor %v)", err, leaked.Load())
	}
}

// TC-004-16 (AC-004-7): timeout klien ditegakkan dan dihitung gagal sementara.
func TestTC004_16_ClientTimeout(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	began := time.Now()
	_, err := complaint.NewDeepSeek(slow.URL, testKey, 200*time.Millisecond).Classify(context.Background(), "teks")
	if err == nil || !complaint.IsTransient(err) || time.Since(began) > time.Second {
		t.Fatalf("timeout tidak ditegakkan: %v setelah %v", err, time.Since(began))
	}
}

// Batch beruntun: 25 keluhan habis dalam satu putaran (batch 10 → langsung batch berikutnya bila penuh).
func TestWorkerDrainsFullBatches(t *testing.T) {
	e := newEnv(t)
	for i := range 5 {
		p := e.placeOrder(t, fmt.Sprintf("P-%d", i))
		for j := range 5 {
			e.newComplaint(t, p, fmt.Sprintf("cmp-%d-%04d", i, j), fmt.Sprintf("keluhan nomor %d-%d paket", i, j))
		}
	}
	f := newFake(t, okReply(0.9, "ringkas"))
	st, err := e.worker(t, f, nil).RunOnce(context.Background())
	if err != nil || st.Classified != 25 {
		t.Fatalf("RunOnce = %+v, %v", st, err)
	}
}

func logLines(logs, msg string) []map[string]any {
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(logs), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil && m["msg"] == msg {
			out = append(out, m)
		}
	}
	return out
}

// Circuit breaker dipakai worker per panggilan: penyedia mati, 7 keluhan → hanya 5 panggilan (lalu terbuka); 2 sisanya
// dilepas tanpa menghabiskan percobaan.
func TestWorkerStopsCallingWhenCircuitOpens(t *testing.T) {
	e := newEnv(t)
	for i := range 7 {
		p := e.placeOrder(t, fmt.Sprintf("P-%d", i))
		e.newComplaint(t, p, fmt.Sprintf("cmp-cb-%04d", i), fmt.Sprintf("keluhan nomor %d tentang paket", i))
	}
	f := newFake(t, func(int, string) (int, string, string) { return 503, "", "" })
	opts := complaint.WorkerOptions{Interval: time.Hour, Batch: 10, Parallel: 1, RatePerMinute: 600}
	w := complaint.NewWorker(e.pool, complaint.NewDeepSeek(f.srv.URL, testKey, time.Second), prometheus.NewRegistry(), opts)
	if _, err := w.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c := f.calls.Load(); c != 5 {
		t.Fatalf("panggilan = %d, ingin 5 (circuit breaker terbuka)", c)
	}
	if n := e.count(t, "SELECT count(*) FROM complaints WHERE attempts = 0 AND lease_token IS NULL AND status = 'RECEIVED'"); n != 2 {
		t.Fatalf("keluhan yang tertahan breaker tanpa percobaan terpakai = %d, ingin 2", n)
	}
}

// Batas global per menit dipakai worker: RatePerMinute 3, 5 keluhan → satu putaran mengklasifikasikan 3.
func TestWorkerRespectsGlobalRate(t *testing.T) {
	e := newEnv(t)
	for i := range 5 {
		p := e.placeOrder(t, fmt.Sprintf("P-%d", i))
		e.newComplaint(t, p, fmt.Sprintf("cmp-rl-%04d", i), fmt.Sprintf("keluhan nomor %d tentang paket", i))
	}
	f := newFake(t, okReply(0.9, "ringkas"))
	opts := complaint.WorkerOptions{Interval: time.Hour, Batch: 10, Parallel: 4, RatePerMinute: 3}
	w := complaint.NewWorker(e.pool, complaint.NewDeepSeek(f.srv.URL, testKey, time.Second), prometheus.NewRegistry(), opts)
	st, err := w.RunOnce(context.Background())
	if err != nil || st.Classified != 3 || f.calls.Load() != 3 {
		t.Fatalf("RunOnce = %+v (panggilan %d), %v", st, f.calls.Load(), err)
	}
}

// waitOrFail menunggu channel dengan batas waktu, agar kode yang rusak membuat test gagal cepat, bukan menggantung.
func waitOrFail[T any](t *testing.T, ch <-chan T, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal(what)
	}
}
