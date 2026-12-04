package order

import "context"

// Detail adalah order beserta data pribadi pelanggan; hanya untuk pemegang token keranjang terkait (AC-002-14).
type Detail struct {
	Order           Order
	Customer        Customer
	ShippingAddress string
}

// Get mengembalikan order bila token cocok dengan keranjangnya; order tidak ada dan token salah sama-sama
// ErrOrderNotFound (tanpa membedakan).
func (s *Service) Get(ctx context.Context, orderID, token string) (Detail, error) {
	return Detail{}, nil
}

// DetailJSON menyusun body GET order: ringkasan + data pelanggan.
func DetailJSON(d Detail) ([]byte, error) { return nil, nil }
