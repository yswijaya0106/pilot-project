package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// validSecret sintetis (≥ 32 byte) dipakai env() kecuali test mengisi FAKEPAY_WEBHOOK_SECRET sendiri.
var validSecret = strings.Repeat("c", 40)

// validDeepSeekKey sintetis berentropi rendah (repo publik, standar 8).
var validDeepSeekKey = strings.Repeat("d", 40)

func env(m map[string]string) func(string) string {
	return func(k string) string {
		if v, ok := m[k]; ok {
			return v
		}
		if k == "FAKEPAY_WEBHOOK_SECRET" {
			return validSecret
		}
		if k == "DEEPSEEK_API_KEY" {
			return validDeepSeekKey
		}
		return ""
	}
}

func TestLoad_Defaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := Config{Name: "pilot-order", Env: "dev", HTTPAddr: ":8080", LogLevel: "info", ShutdownTimeout: 10 * time.Second, DBMaxConns: 10, WebhookSecret: validSecret, ExpiryJobEnabled: true, ComplaintClassifierEnabled: true, DeepSeekAPIKey: validDeepSeekKey}
	if cfg != want {
		t.Fatalf("Load() = %+v, want %+v", cfg, want)
	}
}

func TestLoad_ReadsEnvironment(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"APP_ENV": "staging", "HTTP_ADDR": ":9090", "LOG_LEVEL": "debug", "SHUTDOWN_TIMEOUT": "3s",
		"DATABASE_URL": "postgres://u@h/db", "DB_MAX_CONNS": "4",
	}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Env != "staging" || cfg.HTTPAddr != ":9090" || cfg.LogLevel != "debug" || cfg.ShutdownTimeout != 3*time.Second ||
		cfg.DatabaseURL != "postgres://u@h/db" || cfg.DBMaxConns != 4 {
		t.Fatalf("Load() = %+v", cfg)
	}
}

func TestLoad_RejectsInvalidValues(t *testing.T) {
	cases := map[string]map[string]string{
		"env tidak dikenal":       {"APP_ENV": "prod-ish"},
		"level tidak dikenal":     {"LOG_LEVEL": "verbose"},
		"timeout bukan durasi":    {"SHUTDOWN_TIMEOUT": "sepuluh"},
		"timeout nol":             {"SHUTDOWN_TIMEOUT": "0s"},
		"timeout terlalu panjang": {"SHUTDOWN_TIMEOUT": "5m"},
		"pool bukan angka":        {"DB_MAX_CONNS": "sepuluh"},
		"pool nol":                {"DB_MAX_CONNS": "0"},
		"pool di atas 50":         {"DB_MAX_CONNS": "51"},
		"kill switch bukan bool":  {"EXPIRY_JOB_ENABLED": "mati"},
	}
	for name, m := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(env(m)); err == nil {
				t.Fatalf("Load(%v) error = nil, want error", m)
			}
		})
	}
}

// Rahasia webhook dibaca, yang terlalu pendek ditolak, dan tidak pernah tercetak.
func TestLoad_WebhookSecret(t *testing.T) {
	secret := strings.Repeat("s", 32)
	cfg, err := Load(env(map[string]string{"FAKEPAY_WEBHOOK_SECRET": secret}))
	if err != nil || cfg.WebhookSecret != secret {
		t.Fatalf("Load = %+v, %v", cfg.WebhookSecret == secret, err)
	}
	_, err = Load(env(map[string]string{"FAKEPAY_WEBHOOK_SECRET": "pendek-sekali"}))
	if err == nil {
		t.Fatal("rahasia < 32 byte diterima")
	}
	if strings.Contains(err.Error(), "pendek-sekali") {
		t.Fatalf("pesan error memuat rahasia: %v", err)
	}
	if s := fmt.Sprintf("%v %+v", cfg, cfg); strings.Contains(s, secret) {
		t.Fatalf("Config tercetak beserta rahasia: %s", s)
	}
}

// Review T1 temuan 2: logger JSON proyek mengabaikan String(); Config harus tersensor lewat LogValue.
func TestConfigNeverLoggedWithSecrets(t *testing.T) {
	secret := strings.Repeat("z", 40)
	cfg, err := Load(env(map[string]string{"FAKEPAY_WEBHOOK_SECRET": secret, "DATABASE_URL": "postgres://pilot:sandi-rahasia@db/pilot"}))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("start", "config", cfg, "config_ptr", &cfg)
	for _, leak := range []string{secret, "sandi-rahasia"} {
		if strings.Contains(buf.String(), leak) {
			t.Fatalf("log memuat rahasia: %s", buf.String())
		}
	}
	if !strings.Contains(buf.String(), "pilot-order") {
		t.Fatalf("log Config kosong; redaksi terlalu agresif: %s", buf.String())
	}
}

// TC-003-26: rahasia webhook wajib; tanpa rahasia atau < 32 byte → gagal dengan pesan tanpa nilai rahasia.
func TestTC003_26_WebhookSecretRequired(t *testing.T) {
	short := "pendek-rahasia-31-byte-xxxxxxxx"[:31]
	for name, v := range map[string]string{"kosong": "", "31 byte": short} {
		_, err := Load(env(map[string]string{"FAKEPAY_WEBHOOK_SECRET": v}))
		if err == nil {
			t.Fatalf("%s: Load error = nil", name)
		}
		if !strings.Contains(err.Error(), "FAKEPAY_WEBHOOK_SECRET") || (v != "" && strings.Contains(err.Error(), v)) {
			t.Errorf("%s: pesan = %q", name, err.Error())
		}
	}
}

// Kill switch job kedaluwarsa (plan 003, dampak operasional): default aktif; "false" mematikan.
func TestLoad_ExpiryJobKillSwitch(t *testing.T) {
	for v, want := range map[string]bool{"": true, "true": true, "false": false} {
		cfg, err := Load(env(map[string]string{"EXPIRY_JOB_ENABLED": v}))
		if err != nil || cfg.ExpiryJobEnabled != want {
			t.Errorf("EXPIRY_JOB_ENABLED=%q: %v, %v", v, cfg.ExpiryJobEnabled, err)
		}
	}
}

// TC-004-25: kunci DeepSeek wajib bila klasifikasi aktif; kill switch menghapus kewajiban; override URL hanya dev/test.
func TestTC004_25_ClassifierConfig(t *testing.T) {
	if _, err := Load(env(map[string]string{"DEEPSEEK_API_KEY": ""})); err == nil || !strings.Contains(err.Error(), "DEEPSEEK_API_KEY") {
		t.Fatalf("tanpa kunci (aktif): err = %v", err)
	}
	cfg, err := Load(env(map[string]string{"DEEPSEEK_API_KEY": "", "COMPLAINT_CLASSIFIER_ENABLED": "false"}))
	if err != nil || cfg.ComplaintClassifierEnabled {
		t.Fatalf("kill switch: %+v, %v", cfg.ComplaintClassifierEnabled, err)
	}
	if _, err := Load(env(map[string]string{"COMPLAINT_CLASSIFIER_ENABLED": "mati"})); err == nil {
		t.Fatal("kill switch bukan bool diterima")
	}
	cfg, err = Load(env(map[string]string{"APP_ENV": "test", "DEEPSEEK_API_URL": "http://127.0.0.1:9/chat"}))
	if err != nil || cfg.DeepSeekAPIURL != "http://127.0.0.1:9/chat" {
		t.Fatalf("override URL di test: %q, %v", cfg.DeepSeekAPIURL, err)
	}
	checkURLOverrideRejected(t)
	checkKeyNeverPrinted(t, cfg)
}

func checkKeyNeverPrinted(t *testing.T, cfg Config) {
	t.Helper()
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("start", "config", cfg)
	if strings.Contains(buf.String(), validDeepSeekKey) || strings.Contains(fmt.Sprint(cfg), validDeepSeekKey) {
		t.Fatalf("kunci DeepSeek tercetak: %s", buf.String())
	}
}

func checkURLOverrideRejected(t *testing.T) {
	t.Helper()
	for _, e := range []string{"staging", "production"} {
		if _, err := Load(env(map[string]string{"APP_ENV": e, "DEEPSEEK_API_URL": "https://evil.example.test/chat"})); err == nil {
			t.Errorf("override URL diterima di %s", e)
		}
	}
}

// Review security T1 (P5, S5): override URL hanya loopback (tidak bergantung pada default APP_ENV); URL dan kunci divalidasi.
func TestReviewP5_URLOverrideLoopbackOnly(t *testing.T) {
	for _, u := range []string{"https://evil.example.test/chat", "http://user:pw@127.0.0.1:9/chat", "ftp://127.0.0.1/x", "http://"} {
		if _, err := Load(env(map[string]string{"DEEPSEEK_API_URL": u})); err == nil {
			t.Errorf("override %q diterima (APP_ENV default)", u)
		}
	}
	for _, u := range []string{"http://127.0.0.1:9/chat", "http://localhost:8099/v1/chat", "http://[::1]:9/chat"} {
		if _, err := Load(env(map[string]string{"DEEPSEEK_API_URL": u})); err != nil {
			t.Errorf("override loopback %q ditolak: %v", u, err)
		}
	}
	cfg, err := Load(env(map[string]string{"DEEPSEEK_API_KEY": validDeepSeekKey + "\n"}))
	if err != nil || cfg.DeepSeekAPIKey != validDeepSeekKey {
		t.Fatalf("kunci tidak di-trim: %v", err)
	}
	if _, err := Load(env(map[string]string{"DEEPSEEK_API_KEY": "pendek-sekali"})); err == nil || strings.Contains(err.Error(), "pendek-sekali") {
		t.Fatalf("kunci pendek: err = %v", err)
	}
}
