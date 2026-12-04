// Package idempotency menyimpan hasil permintaan per (keranjang, Idempotency-Key) di tabel idempotency_keys,
// dipakai checkout (spec 002, AC-002-9/10) dan mulai bayar (spec 003, AC-003-1). Operasi masuk ke hash
// permintaan, sehingga key yang sama untuk operasi lain terdeteksi sebagai ErrKeyReused.
package idempotency

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

var (
	// ErrKeyReused: key sudah dipakai untuk permintaan dengan isi atau operasi berbeda.
	ErrKeyReused = errors.New("idempotency key dipakai untuk isi berbeda")
	// ErrInProgress: key tercatat tetapi belum selesai.
	ErrInProgress = errors.New("permintaan dengan idempotency key ini sedang diproses")
)

// Claim mencatat key sebagai IN_PROGRESS dalam tx (replayed = false). Bila key sudah ada: kembalikan body
// tersimpan dengan replayed = true (isi sama), ErrKeyReused (isi beda), atau ErrInProgress. Key COMPLETED selalu
// punya body (CHECK di migrasi 0004). Permintaan bersamaan dengan key sama menunggu di
// unique index sampai transaksi pertama selesai, lalu membaca hasilnya. Klaim ikut batal bila tx batal.
func Claim(ctx context.Context, tx pgx.Tx, cartID, key string, hash []byte) (replay []byte, replayed bool, err error) {
	tag, err := tx.Exec(ctx, `INSERT INTO idempotency_keys (cart_id, key, request_hash, status)
		VALUES ($1::uuid, $2, $3, 'IN_PROGRESS') ON CONFLICT DO NOTHING`, cartID, key, hash)
	if err != nil {
		return nil, false, fmt.Errorf("klaim idempotency key: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return nil, false, nil
	}
	var (
		status string
		stored []byte
		body   []byte
	)
	err = tx.QueryRow(ctx, `SELECT status, request_hash, response_body FROM idempotency_keys
		WHERE cart_id = $1::uuid AND key = $2`, cartID, key).Scan(&status, &stored, &body)
	if err != nil {
		return nil, false, fmt.Errorf("baca idempotency key: %w", err)
	}
	switch {
	case status != "COMPLETED":
		return nil, false, ErrInProgress
	case !bytes.Equal(stored, hash):
		return nil, false, ErrKeyReused
	}
	return body, true, nil
}

// Complete menyimpan respons untuk replay (byte identik, bytea).
func Complete(ctx context.Context, tx pgx.Tx, cartID, key string, status int, body []byte) error {
	if _, err := tx.Exec(ctx, `UPDATE idempotency_keys SET status = 'COMPLETED', response_status = $3, response_body = $4
		WHERE cart_id = $1::uuid AND key = $2`, cartID, key, status, body); err != nil {
		return fmt.Errorf("simpan respons idempotency: %w", err)
	}
	return nil
}
