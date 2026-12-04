package order

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/yswijaya0106/pilot-project/internal/cart"
)

// Detail adalah order beserta data pribadi pelanggan; hanya untuk pemegang token keranjang terkait (AC-002-14).
type Detail struct {
	Order           Order
	Customer        Customer
	ShippingAddress string
}

// dummyHash dipakai saat order tidak ada agar waktu respons mirip dengan token salah.
var dummyHash = cart.HashToken("order-tidak-ada")

// Get mengembalikan order bila token cocok dengan keranjangnya; order tidak ada dan token salah sama-sama
// ErrOrderNotFound (tanpa membedakan). Dua query: order + hash token keranjang, lalu item snapshot.
func (s *Service) Get(ctx context.Context, orderID, token string) (Detail, error) {
	var (
		d    Detail
		hash []byte
	)
	err := s.pool.QueryRow(ctx, `
		SELECT o.id::text, o.cart_id::text, o.status, o.total_amount, o.expires_at, o.created_at,
		       o.customer_name, o.customer_email, o.customer_phone, o.shipping_address, c.token_hash
		FROM orders o JOIN carts c ON c.id = o.cart_id
		WHERE o.id = $1::uuid`, orderID).Scan(&d.Order.ID, &d.Order.CartID, &d.Order.Status, &d.Order.Total,
		&d.Order.ExpiresAt, &d.Order.CreatedAt, &d.Customer.Name, &d.Customer.Email, &d.Customer.Phone,
		&d.ShippingAddress, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		cart.TokenMatches(dummyHash, token)
		return Detail{}, ErrOrderNotFound
	}
	if err != nil {
		return Detail{}, fmt.Errorf("baca order: %w", err)
	}
	if !cart.TokenMatches(hash, token) {
		return Detail{}, ErrOrderNotFound
	}
	rows, err := s.pool.Query(ctx, `SELECT product_id::text, sku, name, quantity, unit_price
		FROM order_items WHERE order_id = $1::uuid ORDER BY product_id`, orderID)
	if err != nil {
		return Detail{}, fmt.Errorf("baca item order: %w", err)
	}
	d.Order.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		err := row.Scan(&it.ProductID, &it.SKU, &it.Name, &it.Quantity, &it.UnitPrice)
		return it, err
	})
	if err != nil {
		return Detail{}, fmt.Errorf("baca item order: %w", err)
	}
	return d, nil
}

// detailJSON = OrderSummary + data pelanggan (kontrak getOrder). Tag JSON eksplisit di sini, bukan dari
// String/LogValue Customer, sehingga respons memuat nilai asli sementara log tetap tersensor.
type detailJSON struct {
	summaryJSON
	Customer        customerJSON `json:"customer"`
	ShippingAddress string       `json:"shipping_address"`
}

type customerJSON struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
}

// DetailJSON menyusun body GET order: ringkasan + data pelanggan.
func DetailJSON(d Detail) ([]byte, error) {
	b, err := json.Marshal(detailJSON{
		summaryJSON:     toSummary(d.Order),
		Customer:        customerJSON(d.Customer),
		ShippingAddress: d.ShippingAddress,
	})
	if err != nil {
		return nil, fmt.Errorf("susun respons order: %w", err)
	}
	return b, nil
}
