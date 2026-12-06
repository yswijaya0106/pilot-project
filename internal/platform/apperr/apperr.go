// Package apperr berisi kode error standar proyek dan pemetaannya ke status HTTP (CLAUDE.md, konvensi).
package apperr

import "net/http"

// Code adalah kode error yang dikirim ke klien di `error.code`.
type Code string

// Kode error standar. Tambahan baru wajib dicatat di kontrak OpenAPI fitur terkait.
const (
	Validation      Code = "VALIDATION_ERROR"
	ProductNotFound Code = "PRODUCT_NOT_FOUND"
	Internal        Code = "INTERNAL"
	Unavailable     Code = "UNAVAILABLE"
)

var statusByCode = map[Code]int{
	Validation:      http.StatusBadRequest,
	ProductNotFound: http.StatusNotFound,
	Internal:        http.StatusInternalServerError,
	Unavailable:     http.StatusServiceUnavailable,
	// fitur 002
	CartNotFound:         http.StatusNotFound,
	OrderNotFound:        http.StatusNotFound,
	CartCheckedOut:       http.StatusConflict,
	CartLimitExceeded:    http.StatusConflict,
	OutOfStock:           http.StatusConflict,
	RequestInProgress:    http.StatusConflict,
	IdempotencyKeyReused: http.StatusUnprocessableEntity,
	// fitur 003
	OrderNotPayable:   http.StatusConflict,
	PaymentInProgress: http.StatusConflict,
	InvalidSignature:  http.StatusUnauthorized,
	// fitur 004
	RateLimited: http.StatusTooManyRequests,
}

// Error adalah error yang aman ditampilkan ke klien.
type Error struct {
	Code    Code
	Message string
	Details map[string]any
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// New membuat Error.
func New(code Code, msg string) *Error { return &Error{Code: code, Message: msg} }

// HTTPStatus memetakan kode error ke status HTTP; kode tidak dikenal menjadi 500.
func HTTPStatus(c Code) int {
	if s, ok := statusByCode[c]; ok {
		return s
	}
	return http.StatusInternalServerError
}

// Kode error fitur 002 (contracts/cart-order.yaml).
const (
	CartNotFound         Code = "CART_NOT_FOUND"
	CartCheckedOut       Code = "CART_CHECKED_OUT"
	CartLimitExceeded    Code = "CART_LIMIT_EXCEEDED"
	OutOfStock           Code = "OUT_OF_STOCK"
	OrderNotFound        Code = "ORDER_NOT_FOUND"
	IdempotencyKeyReused Code = "IDEMPOTENCY_KEY_REUSED"
	RequestInProgress    Code = "REQUEST_IN_PROGRESS"
)

// WithDetails menambahkan field tambahan ke objek error respons (mis. "fields", "shortages").
// Isinya dikirim ke klien, jadi tidak boleh memuat data pribadi atau nilai input.
func (e *Error) WithDetails(key string, v any) *Error {
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	e.Details[key] = v
	return e
}

// Kode error fitur 003 (contracts/payment.yaml).
const (
	OrderNotPayable   Code = "ORDER_NOT_PAYABLE"
	PaymentInProgress Code = "PAYMENT_IN_PROGRESS"
	InvalidSignature  Code = "INVALID_SIGNATURE"
)

// Kode error fitur 004 (contracts/complaint.yaml).
const (
	RateLimited Code = "RATE_LIMITED"
)
