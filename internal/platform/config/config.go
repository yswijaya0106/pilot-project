// Package config membaca konfigurasi layanan dari environment saat startup (standar 1.2: gagal cepat bila tidak valid).
package config

import (
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Config adalah konfigurasi layanan yang sudah divalidasi.
type Config struct {
	Name            string
	Env             string
	HTTPAddr        string
	LogLevel        string
	ShutdownTimeout time.Duration
	DatabaseURL     string // divalidasi saat pool dibuat (db.Open)
	DBMaxConns      int32
	WebhookSecret   string // FAKEPAY_WEBHOOK_SECRET; tidak pernah dicetak (lihat String, LogValue)
	// ExpiryJobEnabled: kill switch job kedaluwarsa (EXPIRY_JOB_ENABLED, default true; ADR 0003).
	ExpiryJobEnabled bool
	// ComplaintClassifierEnabled: kill switch klasifikasi keluhan (COMPLAINT_CLASSIFIER_ENABLED, default true; ADR 0004).
	ComplaintClassifierEnabled bool
	// DeepSeekAPIKey: wajib bila klasifikasi aktif (TC-004-25); tidak pernah dicetak.
	DeepSeekAPIKey string
	// DeepSeekAPIURL: override penyedia (penyedia tiruan); hanya diterima di APP_ENV dev/test.
	DeepSeekAPIURL string
}

var (
	validEnvs   = map[string]bool{"dev": true, "test": true, "staging": true, "production": true}
	validLevels = map[string]bool{"debug": true, "info": true, "warn": true, "error": true}
)

const (
	maxShutdownTimeout = time.Minute
	minWebhookSecret   = 32 // byte; HMAC-SHA256 (plan 003, threat model S)
)

// Load membaca konfigurasi lewat getenv (os.Getenv di produksi, fungsi palsu di test).
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Name:            "pilot-order",
		Env:             orDefault(getenv("APP_ENV"), "dev"),
		HTTPAddr:        orDefault(getenv("HTTP_ADDR"), ":8080"),
		LogLevel:        orDefault(getenv("LOG_LEVEL"), "info"),
		ShutdownTimeout: 10 * time.Second,
		DatabaseURL:     getenv("DATABASE_URL"),
		DBMaxConns:      10,
	}
	if !validEnvs[cfg.Env] {
		return Config{}, fmt.Errorf("APP_ENV %q tidak dikenal", cfg.Env)
	}
	if !validLevels[cfg.LogLevel] {
		return Config{}, fmt.Errorf("LOG_LEVEL %q tidak dikenal", cfg.LogLevel)
	}
	if err := parseShutdownTimeout(getenv("SHUTDOWN_TIMEOUT"), &cfg); err != nil {
		return Config{}, err
	}
	if err := parseMaxConns(getenv("DB_MAX_CONNS"), &cfg); err != nil {
		return Config{}, err
	}
	// Wajib (TC-003-26): tanpa rahasia, webhook tidak bisa diverifikasi. Pesan error tidak memuat nilainya.
	v := getenv("FAKEPAY_WEBHOOK_SECRET")
	if len(v) < minWebhookSecret {
		return Config{}, fmt.Errorf("FAKEPAY_WEBHOOK_SECRET wajib diisi, minimal %d byte (panjang sekarang %d)", minWebhookSecret, len(v))
	}
	cfg.WebhookSecret = v
	switch getenv("EXPIRY_JOB_ENABLED") {
	case "", "true":
		cfg.ExpiryJobEnabled = true
	case "false":
	default:
		return Config{}, fmt.Errorf("EXPIRY_JOB_ENABLED harus true atau false")
	}
	if err := parseClassifier(getenv, &cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

const minDeepSeekKey = 20

// parseClassifier: kill switch, kunci wajib bila aktif (pesan tanpa nilai kunci), override URL hanya dev/test agar
// kunci tidak bisa dikirim ke host lain lewat konfigurasi produksi (plan 004).
func parseClassifier(getenv func(string) string, cfg *Config) error {
	switch getenv("COMPLAINT_CLASSIFIER_ENABLED") {
	case "", "true":
		cfg.ComplaintClassifierEnabled = true
	case "false":
	default:
		return fmt.Errorf("COMPLAINT_CLASSIFIER_ENABLED harus true atau false")
	}
	cfg.DeepSeekAPIKey = strings.TrimSpace(getenv("DEEPSEEK_API_KEY")) // newline dari file secret merusak header
	if cfg.ComplaintClassifierEnabled && len(cfg.DeepSeekAPIKey) < minDeepSeekKey {
		return fmt.Errorf("DEEPSEEK_API_KEY wajib diisi bila COMPLAINT_CLASSIFIER_ENABLED aktif (panjang sekarang %d)", len(cfg.DeepSeekAPIKey))
	}
	if u := getenv("DEEPSEEK_API_URL"); u != "" {
		if err := validOverrideURL(u, cfg.Env); err != nil {
			return err
		}
		cfg.DeepSeekAPIURL = u
	}
	return nil
}

// validOverrideURL: penyedia tiruan hanya di APP_ENV dev/test DAN host loopback, tanpa userinfo, skema http(s).
// Tidak bergantung pada default APP_ENV=dev: produksi yang lupa mengisi APP_ENV tetap tidak bisa mengirim kunci ke
// host lain (review security T1, P5).
func validOverrideURL(raw, env string) error {
	if env != "dev" && env != "test" {
		return fmt.Errorf("DEEPSEEK_API_URL hanya boleh diisi di APP_ENV dev/test (sekarang %s)", env)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Host == "" {
		return fmt.Errorf("DEEPSEEK_API_URL harus URL http(s) tanpa userinfo")
	}
	if !loopback(u.Hostname()) {
		return fmt.Errorf("DEEPSEEK_API_URL hanya boleh menunjuk host loopback (penyedia tiruan)")
	}
	return nil
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func parseShutdownTimeout(v string, cfg *Config) error {
	if v == "" {
		return nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fmt.Errorf("SHUTDOWN_TIMEOUT: %w", err)
	}
	if d <= 0 || d > maxShutdownTimeout {
		return fmt.Errorf("SHUTDOWN_TIMEOUT %s di luar rentang (0, %s]", d, maxShutdownTimeout)
	}
	cfg.ShutdownTimeout = d
	return nil
}

func parseMaxConns(v string, cfg *Config) error {
	if v == "" {
		return nil
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || n < 1 || n > 50 {
		return fmt.Errorf("DB_MAX_CONNS %q harus bilangan 1..50", v)
	}
	cfg.DBMaxConns = int32(n)
	return nil
}

// String menyembunyikan rahasia bila Config tercetak lewat fmt/log.
func (c Config) String() string {
	return fmt.Sprintf("Config{Name:%s Env:%s HTTPAddr:%s LogLevel:%s DBMaxConns:%d WebhookSecret:%s}",
		c.Name, c.Env, c.HTTPAddr, c.LogLevel, c.DBMaxConns, redact(c.WebhookSecret))
}

// GoString dipakai fmt untuk %#v.
func (c Config) GoString() string { return c.String() }

// LogValue dipakai log/slog (JSONHandler mengabaikan String): rahasia webhook dan DATABASE_URL (memuat
// password) tidak pernah masuk log.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("name", c.Name),
		slog.String("env", c.Env),
		slog.String("http_addr", c.HTTPAddr),
		slog.String("log_level", c.LogLevel),
		slog.Duration("shutdown_timeout", c.ShutdownTimeout),
		slog.String("database_url", redact(c.DatabaseURL)),
		slog.Int("db_max_conns", int(c.DBMaxConns)),
		slog.String("webhook_secret", redact(c.WebhookSecret)),
		slog.Bool("expiry_job_enabled", c.ExpiryJobEnabled),
		slog.Bool("complaint_classifier_enabled", c.ComplaintClassifierEnabled),
		slog.String("deepseek_api_key", redact(c.DeepSeekAPIKey)),
		slog.String("deepseek_api_url", c.DeepSeekAPIURL),
	)
}

func redact(s string) string {
	if s == "" {
		return "(kosong)"
	}
	return "[DISENSOR]"
}
