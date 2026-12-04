package payment

import (
	"context"
	"errors"
	"testing"

	"github.com/yswijaya0106/pilot-project/internal/platform/db/dbtest"
)

// Review security T2 temuan 2a: pengaman lapis kedua. Pelanggaran index "satu pembayaran aktif per order" dari
// database nyata (bukan PgError buatan, agar salah ketik nama constraint atau perubahan index ketahuan) harus
// dipetakan ke ErrPaymentInProgress (409), bukan 500.
func TestMapDBErrorActivePaymentIndex(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	var cartID, orderID string
	if err := pool.QueryRow(ctx, `INSERT INTO carts (token_hash) VALUES (sha256('t1')) RETURNING id`).Scan(&cartID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO orders (cart_id, total_amount, customer_name, customer_email, customer_phone, shipping_address, expires_at)
		VALUES ($1, 1000, 'Budi Uji', 'budi.uji@example.test', '+6281200000001', 'Jl. Contoh No. 1, Jakarta', now() + interval '15 minutes')
		RETURNING id`, cartID).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	ins := func(ref string) error {
		_, err := pool.Exec(ctx, "INSERT INTO payments (order_id, provider_ref, amount, status) VALUES ($1, $2, 1000, 'PENDING')", orderID, ref)
		return err
	}
	if err := ins("fp_aaaaaaaaaaaaaaaaaaaaaa"); err != nil {
		t.Fatal(err)
	}
	err := ins("fp_bbbbbbbbbbbbbbbbbbbbbb")
	if err == nil {
		t.Fatal("pembayaran aktif kedua diterima")
	}
	if got := mapDBError(err); !errors.Is(got, ErrPaymentInProgress) {
		t.Fatalf("mapDBError(%v) = %v, ingin ErrPaymentInProgress", err, got)
	}
	// provider_ref duplikat bukan "pembayaran aktif": tidak boleh disamarkan sebagai 409.
	if got := mapDBError(ins("fp_aaaaaaaaaaaaaaaaaaaaaa")); errors.Is(got, ErrPaymentInProgress) {
		t.Fatal("pelanggaran unique lain dipetakan ke ErrPaymentInProgress")
	}
}
