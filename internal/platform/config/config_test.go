package config

import (
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoad_Defaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := Config{Name: "pilot-order", Env: "dev", HTTPAddr: ":8080", LogLevel: "info", ShutdownTimeout: 10 * time.Second, DBMaxConns: 10}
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
	}
	for name, m := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(env(m)); err == nil {
				t.Fatalf("Load(%v) error = nil, want error", m)
			}
		})
	}
}
