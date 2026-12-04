package order

import (
	"context"
	"errors"
	"net/http"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/yswijaya0106/pilot-project/internal/platform/apperr"
	"github.com/yswijaya0106/pilot-project/internal/platform/httpx"
	"github.com/yswijaya0106/pilot-project/internal/platform/ids"
	"github.com/yswijaya0106/pilot-project/internal/platform/logging"
)

// Checkouter adalah bagian Service yang dibutuhkan handler.
type Checkouter interface {
	Checkout(ctx context.Context, cartID, token, key string, in CheckoutInput) (Result, error)
	Get(ctx context.Context, orderID, token string) (Detail, error)
}

// Handler melayani endpoint checkout (contracts/cart-order.yaml).
type Handler struct {
	svc     Checkouter
	results *prometheus.CounterVec
}

// NewHandler membuat Handler dan mendaftarkan metrik checkout_result_total ke reg.
func NewHandler(svc Checkouter, reg prometheus.Registerer) *Handler {
	c := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "checkout_result_total",
		Help: "Hasil checkout: created, replayed, out_of_stock, conflict, not_found, invalid, error.",
	}, []string{"result"})
	reg.MustRegister(c)
	return &Handler{svc: svc, results: c}
}

// Register memasang route checkout ke mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/carts/{id}/checkout", h.checkout)
	mux.HandleFunc("GET /v1/orders/{id}", h.get)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	// Respons memuat data pribadi: jangan disimpan cache browser/proxy. Dipasang untuk semua status agar header
	// 200 dan 404 seragam (review keamanan T4, temuan 1).
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("id")
	if !ids.Valid(id) {
		httpx.WriteError(w, r, invalid("id"))
		return
	}
	notFound := apperr.New(apperr.OrderNotFound, "order tidak ditemukan")
	token, ok := httpx.BearerToken(r)
	if !ok {
		httpx.WriteError(w, r, notFound)
		return
	}
	d, err := h.svc.Get(r.Context(), id, token)
	if errors.Is(err, ErrOrderNotFound) {
		httpx.WriteError(w, r, notFound)
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	body, err := DetailJSON(d)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *Handler) checkout(w http.ResponseWriter, r *http.Request) {
	cartID, key, token, in, err := parseCheckout(w, r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	res, err := h.svc.Checkout(r.Context(), cartID, token, key, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	result := "created"
	if res.Replayed {
		result = "replayed"
	}
	h.results.WithLabelValues(result).Inc()
	if !res.Replayed {
		logging.From(r.Context()).InfoContext(r.Context(), "order created",
			"order_id", res.Order.ID, "cart_id", cartID, "items", len(res.Order.Items), "total", res.Order.Total)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(res.Body) // body identik untuk replay (AC-002-9)
}

// parseCheckout memvalidasi semua input sebelum menyentuh database.
func parseCheckout(w http.ResponseWriter, r *http.Request) (cartID, key, token string, in CheckoutInput, err error) {
	cartID = r.PathValue("id")
	if !ids.Valid(cartID) {
		return "", "", "", in, invalid("id")
	}
	key = r.Header.Get("Idempotency-Key")
	if !ValidKey(key) {
		return "", "", "", in, invalid("Idempotency-Key")
	}
	token, ok := httpx.BearerToken(r)
	if !ok {
		return "", "", "", in, ErrCartNotFound
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return "", "", "", in, invalid("body")
	}
	if bad := Validate(in); len(bad) > 0 {
		return "", "", "", in, invalid(bad...)
	}
	return cartID, key, token, in, nil
}

func invalid(fields ...string) *apperr.Error {
	return apperr.New(apperr.Validation, "input tidak valid").WithDetails("fields", fields)
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	result, mapped := classify(err)
	h.results.WithLabelValues(result).Inc()
	httpx.WriteError(w, r, mapped)
}

// sentinels memetakan error domain ke label metrik dan error klien.
var sentinels = []struct {
	err    error
	result string
	mapped func() error
}{
	{ErrCartNotFound, "not_found", func() error { return apperr.New(apperr.CartNotFound, "keranjang tidak ditemukan") }},
	{ErrCheckedOut, "conflict", func() error { return apperr.New(apperr.CartCheckedOut, "keranjang sudah checkout") }},
	{ErrInProgress, "conflict", func() error {
		return apperr.New(apperr.RequestInProgress, "permintaan sedang diproses; ulangi dengan key yang sama")
	}},
	{ErrKeyReused, "conflict", func() error {
		return apperr.New(apperr.IdempotencyKeyReused, "idempotency key sudah dipakai untuk isi berbeda")
	}},
	{ErrEmptyCart, "invalid", func() error { return invalid("cart") }},
	{ErrLockTimeout, "error", func() error {
		return apperr.New(apperr.Unavailable, "stok sedang sibuk; ulangi dengan key yang sama")
	}},
}

func classify(err error) (string, error) {
	var oos *OutOfStockError
	if errors.As(err, &oos) {
		return "out_of_stock", apperr.New(apperr.OutOfStock, "stok tidak mencukupi").WithDetails("shortages", oos.Shortages)
	}
	for _, s := range sentinels {
		if errors.Is(err, s.err) {
			return s.result, s.mapped()
		}
	}
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return "invalid", ae
	}
	return "error", err
}
