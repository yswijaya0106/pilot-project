package complaint

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yswijaya0106/pilot-project/internal/cart"
	"github.com/yswijaya0106/pilot-project/internal/idempotency"
)

const (
	// MaxPerOrderPerDay: batas keluhan per order per 24 jam (REQ-004-9, G1).
	MaxPerOrderPerDay = 5
	minMessageRunes   = 10
	maxMessageRunes   = 2000
)

// Error domain kirim keluhan.
var (
	ErrOrderNotFound  = errors.New("order tidak ditemukan")
	ErrRateLimited    = errors.New("batas keluhan per order tercapai")
	ErrInvalidMessage = errors.New("pesan keluhan tidak valid")
	ErrUnavailable    = errors.New("menunggu kunci melebihi batas waktu")
)

// RateLimitedError: batas tercapai; RetryAfter = detik sampai keluhan tertua di jendela 24 jam kedaluwarsa.
type RateLimitedError struct{ RetryAfter int }

func (e *RateLimitedError) Error() string { return ErrRateLimited.Error() }

// Unwrap membuat errors.Is(err, ErrRateLimited) bernilai true.
func (e *RateLimitedError) Unwrap() error { return ErrRateLimited }

// Complaint adalah keluhan yang diterima (tanpa teks; teks tidak pernah keluar dari layanan lewat respons).
type Complaint struct {
	ID        string
	OrderID   string
	Status    string
	CreatedAt time.Time
}

// SubmitResult adalah hasil kirim keluhan: body JSON (disimpan untuk replay idempotency, tanpa teks keluhan).
type SubmitResult struct {
	Complaint Complaint
	Body      []byte
	Replayed  bool
}

// Service menjalankan operasi keluhan.
type Service struct {
	pool *pgxpool.Pool
}

// NewService membuat Service.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

var dummyHash = cart.HashToken("order-tidak-ada")

// ValidMessage: 10–2.000 karakter (minimal 10 karakter selain whitespace di tepi, review security T2 S2), tanpa
// karakter kontrol selain baris baru (\n, \r untuk CRLF) dan tab (NUL ditolak PostgreSQL).
func ValidMessage(m string) bool {
	if !utf8.ValidString(m) {
		return false
	}
	n := utf8.RuneCountInString(m)
	if n > maxMessageRunes || utf8.RuneCountInString(strings.TrimSpace(m)) < minMessageRunes {
		return false
	}
	for _, r := range m {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

// Submit menyimpan keluhan RECEIVED untuk order milik pemegang token (REQ-004-1, -9, -10, AC-004-1..3).
//
// Satu transaksi: klaim key (cakupan keranjang; hash memuat operasi + order + isi, tanpa menyimpan teks) → kunci
// order FOR NO KEY UPDATE (menyerialkan hitungan batas) → hitung keluhan 24 jam → INSERT keluhan (teks dengan nomor
// kartu/NIK tersamar) + riwayat → simpan respons. Gagal = semua batal, termasuk klaim key.
func (s *Service) Submit(ctx context.Context, rawOrderID, token, key, message, traceID string) (SubmitResult, error) {
	stored := MaskStored(message)
	if !ValidMessage(stored) {
		return SubmitResult{}, ErrInvalidMessage // mis. pesan yang setelah disamarkan < 10 karakter
	}
	orderID, cartID, err := s.authorize(ctx, rawOrderID, token)
	if err != nil {
		return SubmitResult{}, err
	}
	var res SubmitResult
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '500ms'"); err != nil {
			return fmt.Errorf("lock_timeout: %w", err)
		}
		// Hash dari teks yang SUDAH disamarkan: hash tanpa kunci atas nomor kartu asli bisa dibalik dengan menebak
		// sisa digit (review security T2, B1). Konsekuensi: pesan yang hanya beda nomor kartu, key sama → replay.
		replay, replayed, err := idempotency.Claim(ctx, tx, cartID, key, submitHash(orderID, stored))
		if err != nil {
			return err
		}
		if replayed {
			res = SubmitResult{Body: replay, Replayed: true}
			return nil
		}
		res, err = insertComplaint(ctx, tx, orderID, stored, traceID)
		if err != nil {
			return err
		}
		return idempotency.Complete(ctx, tx, cartID, key, 202, res.Body)
	})
	if err != nil {
		return SubmitResult{}, mapDBError(err)
	}
	return res, nil
}

func insertComplaint(ctx context.Context, tx pgx.Tx, orderID, message, traceID string) (SubmitResult, error) {
	if _, err := tx.Exec(ctx, "SELECT 1 FROM orders WHERE id = $1::uuid FOR NO KEY UPDATE", orderID); err != nil {
		return SubmitResult{}, fmt.Errorf("kunci order: %w", err)
	}
	var (
		recent   int
		waitSecs float64
	)
	if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(extract(epoch FROM min(created_at) + interval '24 hours' - now()), 0)
		FROM complaints WHERE order_id = $1::uuid AND created_at > now() - interval '24 hours'`,
		orderID).Scan(&recent, &waitSecs); err != nil {
		return SubmitResult{}, fmt.Errorf("hitung keluhan: %w", err)
	}
	if recent >= MaxPerOrderPerDay {
		return SubmitResult{}, &RateLimitedError{RetryAfter: max(int(math.Ceil(waitSecs)), 1)}
	}
	c := Complaint{OrderID: orderID, Status: StatusReceived}
	if err := tx.QueryRow(ctx, `INSERT INTO complaints (order_id, message, trace_id) VALUES ($1::uuid, $2, NULLIF($3, ''))
		RETURNING id::text, created_at`, orderID, message, traceID).Scan(&c.ID, &c.CreatedAt); err != nil {
		return SubmitResult{}, fmt.Errorf("simpan keluhan: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO complaint_status_history (complaint_id, from_status, to_status, reason)
		VALUES ($1::uuid, NULL, 'RECEIVED', 'submitted')`, c.ID); err != nil {
		return SubmitResult{}, fmt.Errorf("riwayat keluhan: %w", err)
	}
	b, err := json.Marshal(map[string]any{"id": c.ID, "order_id": c.OrderID, "status": c.Status, "created_at": c.CreatedAt.UTC()})
	if err != nil {
		return SubmitResult{}, fmt.Errorf("susun respons: %w", err)
	}
	return SubmitResult{Complaint: c, Body: b}, nil
}

// authorize: id order kanonik + cart_id bila token cocok; order tidak ada dan token salah sama-sama ErrOrderNotFound.
func (s *Service) authorize(ctx context.Context, rawID, token string) (orderID, cartID string, err error) {
	var hash []byte
	err = s.pool.QueryRow(ctx, `SELECT o.id::text, o.cart_id::text, c.token_hash FROM orders o JOIN carts c ON c.id = o.cart_id
		WHERE o.id = $1::uuid`, rawID).Scan(&orderID, &cartID, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		cart.TokenMatches(dummyHash, token)
		return "", "", ErrOrderNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("baca order: %w", err)
	}
	if !cart.TokenMatches(hash, token) {
		return "", "", ErrOrderNotFound
	}
	return orderID, cartID, nil
}

// submitHash: operasi + order + isi yang sudah disamarkan masuk ke hash; yang disimpan hanya SHA-256.
func submitHash(orderID, message string) []byte {
	h := sha256.Sum256([]byte("complaint.create\x00" + orderID + "\x00" + message))
	return h[:]
}

// mapDBError: lock_timeout/deadlock/statement_timeout → ErrUnavailable (503, aman diulang dengan key yang sama).
func mapDBError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "55P03" || pgErr.Code == "40P01" || pgErr.Code == "57014") {
		return fmt.Errorf("%w (SQLSTATE %s)", ErrUnavailable, pgErr.Code)
	}
	return err
}
