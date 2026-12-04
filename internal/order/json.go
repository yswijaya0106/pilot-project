package order

import (
	"encoding/json"
	"fmt"
	"time"
)

type moneyJSON struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

func idr(v int64) moneyJSON { return moneyJSON{Amount: v, Currency: "IDR"} }

type itemJSON struct {
	ProductID string    `json:"product_id"`
	SKU       string    `json:"sku"`
	Name      string    `json:"name"`
	Quantity  int       `json:"quantity"`
	UnitPrice moneyJSON `json:"unit_price"`
	Subtotal  moneyJSON `json:"subtotal"`
}

// summaryJSON adalah OrderSummary di kontrak: tanpa data pribadi, sehingga aman disimpan untuk replay.
type summaryJSON struct {
	ID        string     `json:"id"`
	CartID    string     `json:"cart_id"`
	Status    string     `json:"status"`
	Items     []itemJSON `json:"items"`
	Total     moneyJSON  `json:"total"`
	ExpiresAt time.Time  `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
}

func toSummary(o Order) summaryJSON {
	s := summaryJSON{ID: o.ID, CartID: o.CartID, Status: o.Status, Items: make([]itemJSON, len(o.Items)),
		Total: idr(o.Total), ExpiresAt: o.ExpiresAt.UTC(), CreatedAt: o.CreatedAt.UTC()}
	for i, it := range o.Items {
		s.Items[i] = itemJSON{ProductID: it.ProductID, SKU: it.SKU, Name: it.Name, Quantity: it.Quantity,
			UnitPrice: idr(it.UnitPrice), Subtotal: idr(it.UnitPrice * int64(it.Quantity))}
	}
	return s
}

// SummaryJSON menyusun body respons checkout.
func SummaryJSON(o Order) ([]byte, error) {
	b, err := json.Marshal(toSummary(o))
	if err != nil {
		return nil, fmt.Errorf("susun respons order: %w", err)
	}
	return b, nil
}
