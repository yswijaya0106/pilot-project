package catalog

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
	"github.com/yswijaya0106/pilot-project/internal/platform/httpx"
	"github.com/yswijaya0106/pilot-project/internal/platform/ids"
)

const (
	defaultLimit = 20
	maxLimit     = 100
)

// Handler melayani endpoint katalog publik (contracts/catalog.yaml).
type Handler struct{ store Store }

// NewHandler membuat Handler.
func NewHandler(s Store) *Handler { return &Handler{store: s} }

// Register memasang route katalog ke mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/products", h.list)
	mux.HandleFunc("GET /v1/products/{id}", h.get)
}

type priceJSON struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

type productJSON struct {
	ID             string    `json:"id"`
	SKU            string    `json:"sku"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Price          priceJSON `json:"price"`
	AvailableStock int       `json:"available_stock"`
}

type pageJSON struct {
	Items      []productJSON `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}

func toJSON(p Product) productJSON {
	return productJSON{
		ID: p.ID, SKU: p.SKU, Name: p.Name, Description: p.Description,
		Price:          priceJSON{Amount: p.PriceAmount, Currency: p.Currency},
		AvailableStock: p.Available,
	}
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	limit, after, err := parseListParams(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	products, err := h.store.ListActive(r.Context(), after, limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	page := pageJSON{Items: make([]productJSON, 0, min(len(products), limit))}
	if len(products) > limit {
		products = products[:limit]
		last := products[limit-1]
		next := EncodeCursor(Cursor{CreatedAt: last.CreatedAt, ID: last.ID})
		page.NextCursor = &next
	}
	for _, p := range products {
		page.Items = append(page.Items, toJSON(p))
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func parseListParams(r *http.Request) (int, *Cursor, error) {
	q := r.URL.Query()
	limit := defaultLimit
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > maxLimit {
			return 0, nil, apperr.New(apperr.Validation, "limit harus bilangan bulat 1..100")
		}
		limit = n
	}
	if !q.Has("cursor") {
		return limit, nil, nil
	}
	c, err := DecodeCursor(q.Get("cursor"))
	if err != nil {
		return 0, nil, apperr.New(apperr.Validation, "cursor tidak valid")
	}
	return limit, &c, nil
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ids.Valid(id) {
		httpx.WriteError(w, r, apperr.New(apperr.Validation, "id produk harus UUID"))
		return
	}
	p, err := h.store.GetActive(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, r, apperr.New(apperr.ProductNotFound, "produk tidak ditemukan"))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toJSON(p))
}
