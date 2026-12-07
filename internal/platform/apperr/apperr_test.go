package apperr

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestHTTPStatus(t *testing.T) {
	cases := map[Code]int{
		Validation:           http.StatusBadRequest,
		ProductNotFound:      http.StatusNotFound,
		Internal:             http.StatusInternalServerError,
		Code("UNKNOWN"):      http.StatusInternalServerError,
		CartNotFound:         http.StatusNotFound,
		OrderNotFound:        http.StatusNotFound,
		CartCheckedOut:       http.StatusConflict,
		CartLimitExceeded:    http.StatusConflict,
		OutOfStock:           http.StatusConflict,
		RequestInProgress:    http.StatusConflict,
		IdempotencyKeyReused: http.StatusUnprocessableEntity,
		RateLimited:          http.StatusTooManyRequests,
		OrderNotPayable:      http.StatusConflict,
		PaymentInProgress:    http.StatusConflict,
		InvalidSignature:     http.StatusUnauthorized,
	}
	for code, want := range cases {
		if got := HTTPStatus(code); got != want {
			t.Errorf("HTTPStatus(%s) = %d, want %d", code, got, want)
		}
	}
}

func TestError_IsDetectableWhenWrapped(t *testing.T) {
	err := fmt.Errorf("handler: %w", New(ProductNotFound, "produk tidak ditemukan"))
	var ae *Error
	if !errors.As(err, &ae) || ae.Code != ProductNotFound || ae.Message != "produk tidak ditemukan" {
		t.Fatalf("errors.As gagal atau isi salah: %v", err)
	}
	if ae.Error() != "PRODUCT_NOT_FOUND: produk tidak ditemukan" {
		t.Fatalf("Error() = %q", ae.Error())
	}
}
