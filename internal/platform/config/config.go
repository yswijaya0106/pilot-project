// Package config membaca konfigurasi layanan dari environment saat startup (standar 1.2: gagal cepat bila tidak valid).
package config

import (
	"fmt"
	"time"
)

// Config adalah konfigurasi layanan yang sudah divalidasi.
type Config struct {
	Name            string
	Env             string
	HTTPAddr        string
	LogLevel        string
	ShutdownTimeout time.Duration
}

var (
	validEnvs   = map[string]bool{"dev": true, "test": true, "staging": true, "production": true}
	validLevels = map[string]bool{"debug": true, "info": true, "warn": true, "error": true}
)

const maxShutdownTimeout = time.Minute

// Load membaca konfigurasi lewat getenv (os.Getenv di produksi, fungsi palsu di test).
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Name:            "pilot-order",
		Env:             orDefault(getenv("APP_ENV"), "dev"),
		HTTPAddr:        orDefault(getenv("HTTP_ADDR"), ":8080"),
		LogLevel:        orDefault(getenv("LOG_LEVEL"), "info"),
		ShutdownTimeout: 10 * time.Second,
	}
	if !validEnvs[cfg.Env] {
		return Config{}, fmt.Errorf("APP_ENV %q tidak dikenal", cfg.Env)
	}
	if !validLevels[cfg.LogLevel] {
		return Config{}, fmt.Errorf("LOG_LEVEL %q tidak dikenal", cfg.LogLevel)
	}
	if v := getenv("SHUTDOWN_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("SHUTDOWN_TIMEOUT: %w", err)
		}
		if d <= 0 || d > maxShutdownTimeout {
			return Config{}, fmt.Errorf("SHUTDOWN_TIMEOUT %s di luar rentang (0, %s]", d, maxShutdownTimeout)
		}
		cfg.ShutdownTimeout = d
	}
	return cfg, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
