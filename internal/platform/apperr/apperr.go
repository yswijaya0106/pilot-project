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
}

// Error adalah error yang aman ditampilkan ke klien.
type Error struct {
	Code    Code
	Message string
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
