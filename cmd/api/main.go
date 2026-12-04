// Command api menjalankan layanan HTTP pilot-order.
package main

import (
	"context"
	"io"
	"net/http"
)

// version diisi lewat -ldflags saat build.
var version = "dev"

func newRouter() http.Handler {
	return http.NewServeMux()
}

func run(ctx context.Context, getenv func(string) string, stdout io.Writer, ready chan<- string) error {
	return nil
}

func main() {}
