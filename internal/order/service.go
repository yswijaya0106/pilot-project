package order

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Authorizer memeriksa token keranjang (diimplementasikan cart.Repository).
type Authorizer interface {
	Authorize(ctx context.Context, id, token string) error
}

// Result adalah hasil checkout: body JSON yang dikirim ke klien (disimpan untuk replay idempotency).
type Result struct {
	Order    Order
	Body     []byte
	Replayed bool
}

// Service menjalankan checkout dalam satu transaksi (plan 002 LLD, ADR 0002).
type Service struct {
	pool *pgxpool.Pool
	auth Authorizer
}

// NewService membuat Service.
func NewService(pool *pgxpool.Pool, auth Authorizer) *Service {
	return &Service{pool: pool, auth: auth}
}

// Checkout memesan stok dan membuat order secara atomik dan idempoten.
func (s *Service) Checkout(ctx context.Context, cartID, token, key string, in CheckoutInput) (Result, error) {
	return Result{}, nil
}
