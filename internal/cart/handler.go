package cart

import (
	"errors"
	"net/http"

	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
	"github.com/yswijaya0106/pilot-project/internal/platform/httpx"
	"github.com/yswijaya0106/pilot-project/internal/platform/ids"
)

// Handler melayani endpoint keranjang (contracts/cart-order.yaml).
type Handler struct{ store Store }

// NewHandler membuat Handler.
func NewHandler(s Store) *Handler { return &Handler{store: s} }

// Register memasang route keranjang ke mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/carts", h.create)
	mux.HandleFunc("GET /v1/carts/{id}", h.get)
	mux.HandleFunc("PUT /v1/carts/{id}/items/{product_id}", h.setItem)
}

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

type cartJSON struct {
	ID     string     `json:"id"`
	Token  string     `json:"token,omitempty"` // hanya pada respons pembuatan
	Status string     `json:"status"`
	Items  []itemJSON `json:"items"`
	Total  moneyJSON  `json:"total"`
}

func toJSON(c Cart) cartJSON {
	out := cartJSON{ID: c.ID, Status: c.Status, Items: make([]itemJSON, 0, len(c.Items)), Total: idr(c.Total())}
	for _, it := range c.Items {
		out.Items = append(out.Items, itemJSON{
			ProductID: it.ProductID, SKU: it.SKU, Name: it.Name, Quantity: it.Quantity,
			UnitPrice: idr(it.UnitPrice), Subtotal: idr(it.Subtotal()),
		})
	}
	return out
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	token, hash, err := NewToken()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id, err := h.store.Create(r.Context(), hash)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := toJSON(Cart{ID: id, Status: StatusOpen})
	out.Token = token
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := h.authorize(w, r)
	if !ok {
		return
	}
	h.respondCart(w, r, id)
}

type setItemRequest struct {
	Quantity *int `json:"quantity"`
}

func (h *Handler) setItem(w http.ResponseWriter, r *http.Request) {
	productID := r.PathValue("product_id")
	if !ids.Valid(productID) {
		httpx.WriteError(w, r, validation("product_id"))
		return
	}
	id, ok := h.authorize(w, r)
	if !ok {
		return
	}
	var req setItemRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, validation("quantity"))
		return
	}
	if req.Quantity == nil || *req.Quantity < 0 || *req.Quantity > MaxQuantity {
		httpx.WriteError(w, r, validation("quantity"))
		return
	}
	if err := h.store.SetItem(r.Context(), id, productID, *req.Quantity); err != nil {
		httpx.WriteError(w, r, mapError(err))
		return
	}
	h.respondCart(w, r, id)
}

// authorize memvalidasi ID dan token; gagal → respons sudah ditulis dan ok=false.
func (h *Handler) authorize(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !ids.Valid(id) {
		httpx.WriteError(w, r, validation("id"))
		return "", false
	}
	token, ok := httpx.BearerToken(r)
	if !ok {
		httpx.WriteError(w, r, mapError(ErrNotFound))
		return "", false
	}
	if err := h.store.Authorize(r.Context(), id, token); err != nil {
		httpx.WriteError(w, r, mapError(err))
		return "", false
	}
	return id, true
}

func (h *Handler) respondCart(w http.ResponseWriter, r *http.Request, id string) {
	c, err := h.store.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, mapError(err))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toJSON(c))
}

func validation(field string) *apperr.Error {
	return apperr.New(apperr.Validation, "input tidak valid").WithDetails("fields", []string{field})
}

func mapError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return apperr.New(apperr.CartNotFound, "keranjang tidak ditemukan")
	case errors.Is(err, ErrCheckedOut):
		return apperr.New(apperr.CartCheckedOut, "keranjang sudah checkout dan tidak bisa diubah")
	case errors.Is(err, ErrLimitExceeded):
		return apperr.New(apperr.CartLimitExceeded, "keranjang maksimal 20 produk")
	case errors.Is(err, ErrProductNotFound):
		return apperr.New(apperr.ProductNotFound, "produk tidak ditemukan")
	}
	return err
}
