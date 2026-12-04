package catalog

import "net/http"

// Handler melayani endpoint katalog publik (contracts/catalog.yaml).
type Handler struct{ store Store }

// NewHandler membuat Handler.
func NewHandler(s Store) *Handler { return &Handler{store: s} }

// Register memasang route katalog ke mux.
func (h *Handler) Register(mux *http.ServeMux) {}
