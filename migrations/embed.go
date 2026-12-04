// Package migrations menyimpan migrasi SQL yang ditanam ke binary. Nama file: NNNN_judul.sql, dijalankan berurutan.
// Pola expand → migrate → contract (standar 1.2); file yang sudah dirilis tidak pernah diubah.
package migrations

import "embed"

// FS berisi semua file migrasi.
//
//go:embed *.sql
var FS embed.FS
