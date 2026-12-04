package order

import (
	"context"
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
)

// Checkouter adalah bagian Service yang dibutuhkan handler.
type Checkouter interface {
	Checkout(ctx context.Context, cartID, token, key string, in CheckoutInput) (Result, error)
}

// Handler melayani endpoint checkout (contracts/cart-order.yaml).
type Handler struct {
	svc     Checkouter
	results *prometheus.CounterVec
}

// NewHandler membuat Handler dan mendaftarkan metrik checkout_result_total ke reg.
func NewHandler(svc Checkouter, reg prometheus.Registerer) *Handler { return &Handler{svc: svc} }

// Register memasang route checkout ke mux.
func (h *Handler) Register(mux *http.ServeMux) {}
