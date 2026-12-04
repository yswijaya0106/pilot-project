package payment

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yswijaya0106/pilot-project/internal/cart"
	"github.com/yswijaya0106/pilot-project/internal/idempotency"
)

// Status pembayaran (plan 003, state machine).
const (
	StatusPending  = "PENDING"
	StatusPaid     = "PAID"
	StatusFailed   = "FAILED"
	StatusExpired  = "EXPIRED"
	StatusMismatch = "MISMATCH"
	StatusPaidLate = "PAID_LATE"
)

// Currency adalah satu-satunya mata uang (kontrak Money).
const Currency = "IDR"

// payURLBase: halaman bayar simulasi di domain .invalid (RFC 2606), tidak bisa diakses.
const payURLBase = "https://pay.fakepay.invalid/p/"

// Error domain mulai bayar.
var (
	ErrOrderNotFound     = errors.New("order tidak ditemukan")
	ErrOrderNotPayable   = errors.New("order tidak bisa dibayar")
	ErrPaymentInProgress = errors.New("sudah ada pembayaran aktif")
	ErrUnavailable       = errors.New("menunggu kunci melebihi batas waktu")
)

// Payment adalah pembayaran (tanpa data pribadi).
type Payment struct {
	ID          string
	OrderID     string
	ProviderRef string
	Status      string
	Amount      int64
	CreatedAt   time.Time
}

// StartResult adalah hasil mulai bayar: body JSON (disimpan untuk replay idempotency).
type StartResult struct {
	Payment  Payment
	Body     []byte
	Replayed bool
}

// Service menjalankan operasi pembayaran.
type Service struct {
	pool *pgxpool.Pool
}

// NewService membuat Service.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// dummyHash dipakai saat order tidak ada agar waktu respons mirip dengan token salah.
var dummyHash = cart.HashToken("order-tidak-ada")

// Start membuat pembayaran PENDING untuk order milik pemegang token (REQ-003-1, AC-003-1/2).
//
// Satu transaksi: klaim key (cakupan keranjang order) → kunci order FOR NO KEY UPDATE (urutan kunci plan 003:
// order → pembayaran → stok; kompatibel dengan kunci FK dari INSERT payments) → order harus PENDING_PAYMENT dan
// belum lewat expires_at → tidak ada pembayaran aktif → INSERT payments → simpan respons. Gagal = semua batal.
func (s *Service) Start(ctx context.Context, orderID, token, key string) (StartResult, error) {
	orderID, cartID, err := s.authorize(ctx, orderID, token)
	if err != nil {
		return StartResult{}, err
	}
	var res StartResult
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// lock_timeout < statement_timeout (db.StatementTimeoutMS): menunggu kunci → 55P03 → 503.
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '500ms'"); err != nil {
			return fmt.Errorf("lock_timeout: %w", err)
		}
		replay, replayed, err := idempotency.Claim(ctx, tx, cartID, key, startHash(orderID))
		if err != nil {
			return err
		}
		if replayed {
			res = StartResult{Body: replay, Replayed: true}
			return nil
		}
		res, err = createPayment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		return idempotency.Complete(ctx, tx, cartID, key, 201, res.Body)
	})
	if err != nil {
		return StartResult{}, mapDBError(err)
	}
	return res, nil
}

// authorize mengembalikan id order kanonik (dari DB, huruf kecil) dan cart_id bila token cocok; order tidak ada
// dan token salah sama-sama ErrOrderNotFound (seperti GET order, AC-002-14). Id kanonik dipakai untuk hash
// idempotency dan respons, sehingga penulisan uuid huruf besar/kecil adalah order yang sama (review security T2).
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

func createPayment(ctx context.Context, tx pgx.Tx, orderID string) (StartResult, error) {
	var (
		status  string
		total   int64
		expired bool
	)
	if err := tx.QueryRow(ctx, `SELECT status, total_amount, expires_at <= now() FROM orders WHERE id = $1::uuid FOR NO KEY UPDATE`,
		orderID).Scan(&status, &total, &expired); err != nil {
		return StartResult{}, fmt.Errorf("kunci order: %w", err)
	}
	if status != "PENDING_PAYMENT" || expired {
		return StartResult{}, ErrOrderNotPayable
	}
	var active bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payments WHERE order_id = $1::uuid AND status IN ('PENDING', 'PAID'))`,
		orderID).Scan(&active); err != nil {
		return StartResult{}, fmt.Errorf("cek pembayaran aktif: %w", err)
	}
	if active {
		return StartResult{}, ErrPaymentInProgress
	}
	ref, err := NewProviderRef()
	if err != nil {
		return StartResult{}, err
	}
	p := Payment{OrderID: orderID, ProviderRef: ref, Status: StatusPending, Amount: total}
	if err := tx.QueryRow(ctx, `INSERT INTO payments (order_id, provider_ref, amount, currency, status)
		VALUES ($1::uuid, $2, $3, $4, $5) RETURNING id::text, created_at`,
		orderID, ref, total, Currency, StatusPending).Scan(&p.ID, &p.CreatedAt); err != nil {
		return StartResult{}, fmt.Errorf("buat pembayaran: %w", err)
	}
	body, err := PaymentJSON(p)
	if err != nil {
		return StartResult{}, err
	}
	return StartResult{Payment: p, Body: body}, nil
}

// startHash: operasi + order masuk ke hash, sehingga key checkout atau key untuk order lain → ErrKeyReused.
func startHash(orderID string) []byte {
	h := sha256.Sum256([]byte("payment.start\x00" + orderID))
	return h[:]
}

// NewProviderRef membuat referensi penyedia: "fp_" + 128 bit acak (base64url, 22 karakter).
func NewProviderRef() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("provider_ref: %w", err)
	}
	return "fp_" + base64.RawURLEncoding.EncodeToString(b), nil
}

type moneyJSON struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

type paymentJSON struct {
	ID          string    `json:"id"`
	OrderID     string    `json:"order_id"`
	ProviderRef string    `json:"provider_ref"`
	Status      string    `json:"status"`
	Amount      moneyJSON `json:"amount"`
	PayURL      string    `json:"pay_url"`
	CreatedAt   time.Time `json:"created_at"`
}

// PaymentJSON menyusun body Payment (kontrak payment.yaml).
func PaymentJSON(p Payment) ([]byte, error) {
	b, err := json.Marshal(paymentJSON{
		ID: p.ID, OrderID: p.OrderID, ProviderRef: p.ProviderRef, Status: p.Status,
		Amount: moneyJSON{Amount: p.Amount, Currency: Currency}, PayURL: payURLBase + p.ProviderRef,
		CreatedAt: p.CreatedAt.UTC(),
	})
	if err != nil {
		return nil, fmt.Errorf("susun respons pembayaran: %w", err)
	}
	return b, nil
}

// mapDBError: lock_timeout (55P03), deadlock (40P01), statement_timeout (57014) → ErrUnavailable (503, aman
// diulang); pelanggaran index "satu pembayaran aktif per order" (23505) → ErrPaymentInProgress (pengaman bila
// pemeriksaan di bawah kunci terlewati).
func mapDBError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.Code == "55P03" || pgErr.Code == "40P01" || pgErr.Code == "57014":
			// SQLSTATE dipertahankan di pesan untuk diagnosis log (review security T4 saran 5); klien tetap
			// menerima pesan generik dari handler.
			return fmt.Errorf("%w (SQLSTATE %s)", ErrUnavailable, pgErr.Code)
		case pgErr.Code == "23505" && pgErr.ConstraintName == "payments_one_active_per_order":
			return ErrPaymentInProgress
		}
	}
	return err
}
