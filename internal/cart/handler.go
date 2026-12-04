package cart

import "net/http"

// Handler melayani endpoint keranjang (contracts/cart-order.yaml).
type Handler struct{ store Store }

// NewHandler membuat Handler.
func NewHandler(s Store) *Handler { return &Handler{store: s} }

// Register memasang route keranjang ke mux.
func (h *Handler) Register(mux *http.ServeMux) {}
