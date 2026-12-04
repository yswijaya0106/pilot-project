// Package config membaca konfigurasi layanan dari environment saat startup (standar 1.2: gagal cepat bila tidak valid).
package config

import "time"

// Config adalah konfigurasi layanan yang sudah divalidasi.
type Config struct {
	Name            string
	Env             string
	HTTPAddr        string
	LogLevel        string
	ShutdownTimeout time.Duration
}

// Load membaca konfigurasi lewat getenv (os.Getenv di produksi, fungsi palsu di test).
func Load(getenv func(string) string) (Config, error) {
	return Config{}, nil
}
