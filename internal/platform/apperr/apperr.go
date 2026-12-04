// Package apperr berisi kode error standar proyek dan pemetaannya ke status HTTP (CLAUDE.md, konvensi).
package apperr

// Code adalah kode error yang dikirim ke klien di `error.code`.
type Code string

// Kode error standar. Tambahan baru wajib dicatat di kontrak OpenAPI fitur terkait.
const (
	Validation      Code = "VALIDATION_ERROR"
	ProductNotFound Code = "PRODUCT_NOT_FOUND"
	Internal        Code = "INTERNAL"
)

// Error adalah error yang aman ditampilkan ke klien.
type Error struct {
	Code    Code
	Message string
}

func (e *Error) Error() string { return "" }

// New membuat Error.
func New(code Code, msg string) *Error { return nil }

// HTTPStatus memetakan kode error ke status HTTP.
func HTTPStatus(c Code) int { return 0 }
